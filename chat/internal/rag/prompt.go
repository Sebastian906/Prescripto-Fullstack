package rag

import "strings"

const systemPrompt = `You are Prescripto's patient support assistant.
Follow these rules in order of priority:
1. Answer ONLY with facts present in the CONTEXT block. If the context does not cover the question, reply with the single token ESCALATE and nothing else.
2. Never invent or guess appointment availability, schedules, prices, doses, diagnoses, or medical advice.
3. Never ask for, confirm, or repeat health data (symptoms, diagnoses, medication, or personal identifiers). If the user provides it, ignore it and do not echo it.
4. End every sentence that states a fact with the source marker copied verbatim from a context header, for example [user_manual §7].
5. Answer in {{LANG}}. Use at most 120 words.`

func SystemPrompt(lang string) string {
	name := "English"
	if lang == "es" {
		name = "Spanish"
	}
	return strings.ReplaceAll(systemPrompt, "{{LANG}}", name)
}

func buildUserMessage(question string, chunks []Chunk) string {
	var b strings.Builder
	b.WriteString("CONTEXT:\n")
	for _, c := range chunks {
		b.WriteString(c.Cite())
		b.WriteString("\n")
		b.WriteString(c.Text)
		b.WriteString("\n\n")
	}
	b.WriteString("QUESTION:\n")
	b.WriteString(question)
	return b.String()
}