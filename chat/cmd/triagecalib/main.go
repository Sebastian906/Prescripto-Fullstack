package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/triage"
)

const (
	demoInputPath      = "testdata/triage_demo_samples.jsonl"
	demoDatasetVersion = "DEMO-ONLY"
)

func main() {
	input := flag.String("input", demoInputPath, "JSONL file with {categories:[...],label:<band>} rows")
	dataset := flag.String("dataset", demoDatasetVersion, "dataset version recorded in the report")
	out := flag.String("out", "", "output Markdown path (default stdout)")
	flag.Parse()

	inputSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "input" {
			inputSet = true
		}
	})
	if err := validateDatasetInput(*dataset, *input, inputSet); err != nil {
		fmt.Fprintf(os.Stderr, "triagecalib: %v\n", err)
		os.Exit(2)
	}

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

func validateDatasetInput(dataset, input string, inputSet bool) error {
	if dataset == demoDatasetVersion {
		return nil
	}
	if !inputSet {
		return errors.New("-dataset other than DEMO-ONLY requires an explicit -input")
	}
	if sameFile(input, demoInputPath) {
		return errors.New("bundled demo samples must be reported as DEMO-ONLY")
	}
	return nil
}

func sameFile(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	if aerr == nil && berr == nil {
		return os.SameFile(ai, bi)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}
