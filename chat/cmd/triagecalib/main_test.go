package main

import "testing"

func TestValidateDatasetInput(t *testing.T) {
	cases := []struct {
		name     string
		dataset  string
		input    string
		inputSet bool
		wantErr  bool
	}{
		{"bundled default stays demo", "DEMO-ONLY", demoInputPath, false, false},
		{"real dataset requires explicit input", "v1.0.0", demoInputPath, false, true},
		{"demo fixture cannot be relabeled", "v1.0.0", demoInputPath, true, true},
		{"real dataset with explicit approved input", "v1.0.0", "approved.jsonl", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateDatasetInput(tc.dataset, tc.input, tc.inputSet)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateDatasetInput() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
