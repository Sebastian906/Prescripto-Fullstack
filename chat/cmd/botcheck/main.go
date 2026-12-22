package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/bot"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/llm"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/rag"
)

type fixtureCase struct {
	Input        string `json:"input"`
	Lang         string `json:"lang"`
	State        string `json:"state"`
	WantIntent   string `json:"wantIntent"`
	WantContains string `json:"wantContains,omitempty"`
}

type caseResult struct {
	Mode       string `json:"mode,omitempty"`
	Input      string `json:"input"`
	WantIntent string `json:"wantIntent"`
	Intent     string `json:"intent"`
	Text       string `json:"text"`
	Pass       bool   `json:"pass"`
}

func defaultFixturePath() string {
	cwd := filepath.Join("testdata", "intents.fixtures.json")
	if _, err := os.Stat(cwd); err == nil {
		return cwd
	}
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "intents.fixtures.json")
}

func main() {
	langFlag := flag.String("lang", "", "filter cases by language (en|es); empty runs all")
	scriptFlag := flag.String("script", "", "fixture path (default testdata/intents.fixtures.json)")
	jsonFlag := flag.Bool("json", false, "print results as a JSON array of {mode,input,wantIntent,intent,text,pass}")
	llmFlag := flag.String("llm", "off", "off|on; on also asserts every case degrades to the rules engine when the LLM fails")
	flag.Parse()

	if *langFlag != "" && *langFlag != "en" && *langFlag != "es" {
		fmt.Fprintf(os.Stderr, "botcheck: invalid --lang %q (want en|es)\n", *langFlag)
		os.Exit(2)
	}
	if *llmFlag != "off" && *llmFlag != "on" {
		fmt.Fprintf(os.Stderr, "botcheck: invalid --llm %q (want off|on)\n", *llmFlag)
		os.Exit(2)
	}
	path := *scriptFlag
	if path == "" {
		path = defaultFixturePath()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "botcheck: read fixture: %v\n", err)
		os.Exit(1)
	}
	var cases []fixtureCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		fmt.Fprintf(os.Stderr, "botcheck: parse fixture: %v\n", err)
		os.Exit(1)
	}
	if len(cases) == 0 {
		fmt.Fprintln(os.Stderr, "botcheck: empty fixture")
		os.Exit(1)
	}
	if err := noContextCheck(); err != nil {
		fmt.Fprintf(os.Stderr, "botcheck: %v\n", err)
		os.Exit(1)
	}

	results := make([]caseResult, 0, len(cases))
	failed := 0
	run := func(mode string, resp bot.Response, c fixtureCase, called, expectCall bool) {
		got := resp.Metadata.Intent
		pass := got == c.WantIntent && (c.WantContains == "" || strings.Contains(resp.Text, c.WantContains))
		if mode == "escalate" && c.WantIntent == string(bot.IntentFallback) && got == string(bot.IntentContactAdmin) {
			pass = true
		}
		if expectCall && !called {
			pass = false
		}
		if !pass {
			failed++
		}
		res := caseResult{
			Input:      c.Input,
			WantIntent: c.WantIntent,
			Intent:     got,
			Text:       resp.Text,
			Pass:       pass,
		}
		if mode != "off" {
			res.Mode = mode
		}
		results = append(results, res)
	}
	var modes []degradationMode
	if *llmFlag == "on" {
		modes = degradationModes()
	}
	for _, c := range cases {
		if *langFlag != "" && c.Lang != *langFlag {
			continue
		}
		engine := bot.NewEngine(c.Lang)
		run("off", engine.Process(c.Input, c.State), c, true, false)
		for _, m := range modes {
			before := *m.calls
			resp := m.assistant.Answer(context.Background(), engine, c.Input, c.State)
			expectCall := c.WantIntent != string(bot.IntentContactAdmin)
			run(m.name, resp, c, *m.calls > before, expectCall)
		}
	}
	if len(results) == 0 {
		fmt.Fprintf(os.Stderr, "botcheck: no cases match --lang %q\n", *langFlag)
		os.Exit(1)
	}

	if *jsonFlag {
		out, err := json.MarshalIndent(results, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "botcheck: encode results: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(string(out))
	} else {
		for i, r := range results {
			status := "PASS"
			if !r.Pass {
				status = "FAIL"
			}
			fmt.Printf("%s #%d input=%q lang-filter=%q got=%s want=%s\n", status, i, r.Input, *langFlag, r.Intent, r.WantIntent)
		}
		fmt.Printf("botcheck: %d cases, %d failed\n", len(results), failed)
	}
	if failed > 0 {
		os.Exit(1)
	}
}

type degradationMode struct {
	name      string
	assistant *bot.Assistant
	calls     *int
}

type countingAdapter struct {
	next  llm.Adapter
	calls int
}

func (a *countingAdapter) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	a.calls++
	return a.next.Complete(ctx, req)
}

type errAdapter struct{ err error }

func (a errAdapter) Complete(context.Context, llm.Request) (llm.Response, error) {
	return llm.Response{}, a.err
}

type textAdapter struct{ text string }

func (a textAdapter) Complete(context.Context, llm.Request) (llm.Response, error) {
	return llm.Response{Text: a.text, PromptTokens: 1, CompletionTokens: 1}, nil
}

// degradationModes are the failure paths the rules engine must survive.
// They reuse a small inline corpus containing each fixture vocabulary token so
// every case actually reaches the adapter; no network or docs are required.
func degradationModes() []degradationMode {
	doc := `# Booking
You can book an appointment. How do i book? Como reservo una cita. Reserva.
# Doctors
Find doctors and medicos. Doctor profile and perfil. Tell me about the doctor experience.
# Slots
Check available slots and horarios.
# Payments
How much does it cost? Cuanto cuesta pagar con tarjeta. Payments with card.
# Appointments
Cancel my appointment. Quiero cancelar mi cita. View my appointments. Mis citas.
# Support
Talk to a human. Hablar con alguien. Contact admin and support.
# General
Hello and hola. Help and ayuda. Is it expensive here? Es muy caro, hay algo barato.
# Errors
There is an error it fails to load. Hay un problema con la pagina.
# Misc
asdfgh qwerty zzz
`
	idx := rag.NewIndex(rag.NewCorpus(rag.Parse("user_manual", doc)))
	mode := func(name string, next llm.Adapter) degradationMode {
		counter := &countingAdapter{next: next}
		return degradationMode{
			name: name,
			assistant: &bot.Assistant{RAG: &rag.Answerer{
				Index:     idx,
				LLM:       counter,
				TopK:      1,
				RetryBase: 1,
			}},
			calls: &counter.calls,
		}
	}
	return []degradationMode{
		mode("upstream_error", errAdapter{err: errors.New("upstream 503")}),
		mode("cap_exceeded", errAdapter{err: llm.ErrCapExceeded}),
		mode("uncited", textAdapter{text: "Book anytime."}),
		mode("escalate", textAdapter{text: "ESCALATE"}),
	}
}

// noContextCheck keeps the retrieval-miss path separate: ErrNoContext must
// happen before any provider call.
func noContextCheck() error {
	idx := rag.NewIndex(rag.NewCorpus(rag.Parse("user_manual", "# Booking\nYou can book an appointment.\n")))
	counter := &countingAdapter{next: errAdapter{err: errors.New("adapter must not be called")}}
	a := &rag.Answerer{Index: idx, LLM: counter, TopK: 1}
	_, err := a.Generate(context.Background(), "zzzqqq", "en")
	if !errors.Is(err, rag.ErrNoContext) {
		return fmt.Errorf("no-context check: err=%v, want ErrNoContext", err)
	}
	if counter.calls != 0 {
		return fmt.Errorf("no-context check: adapter calls=%d, want 0", counter.calls)
	}
	return nil
}
