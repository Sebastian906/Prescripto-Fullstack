package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/triage"
)

func main() {
	input := flag.String("input", "testdata/triage_demo_samples.jsonl", "JSONL file with {categories:[...],label:<band>} rows")
	dataset := flag.String("dataset", "DEMO-ONLY", "dataset version recorded in the report")
	out := flag.String("out", "", "output Markdown path (default stdout)")
	flag.Parse()

	raw, err := os.ReadFile(*input)
	if err != nil {
		fmt.Fprintf(os.Stderr, "triagecalib: read input: %v\n", err)
		os.Exit(1)
	}
	var samples []triage.Sample
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var s triage.Sample
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			fmt.Fprintf(os.Stderr, "triagecalib: line %d: %v\n", i+1, err)
			os.Exit(1)
		}
		samples = append(samples, s)
	}
	report, err := triage.Calibrate(samples, *dataset)
	if err != nil {
		fmt.Fprintf(os.Stderr, "triagecalib: %v\n", err)
		os.Exit(1)
	}
	md := report.Markdown()
	if *out == "" {
		fmt.Print(md)
		return
	}
	if err := os.WriteFile(*out, []byte(md), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "triagecalib: write output: %v\n", err)
		os.Exit(1)
	}
}