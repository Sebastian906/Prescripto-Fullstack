package rag

import (
	"strings"
	"testing"
)

func TestRedactFixtures(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
		kind string
	}{
		{"email", "mi correo es juan.perez@example.com, escríbeme", "mi correo es [EMAIL], escríbeme", "EMAIL"},
		{"phone", "llámame al +52 55 1234 5678 por favor", "llámame al [PHONE] por favor", "PHONE"},
		{"card", "pagué con 4111 1111 1111 1111 ayer", "pagué con [CARD] ayer", "CARD"},
		{"curp", "CURP: PEGJ850101HDFRRN09", "CURP: [CURP]", "CURP"},
		{"rfc", "RFC: PEGJ850101AB1", "RFC: [RFC]", "RFC"},
		{"nss", "NSS 12345678901", "NSS [NSS]", "NSS"},
		{"appointment_id", "mi cita es 65a1b2c3d4e5f60718293a4b", "mi cita es [APPT_ID]", "APPT_ID"},
		{"dob", "fecha de nacimiento: 1990-05-17", "[DOB]", "DOB"},
		{"plain", "¿Cómo reservo una cita?", "¿Cómo reservo una cita?", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, spans := Redact(tc.in)
			if got != tc.want {
				t.Fatalf("Redact(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if tc.kind == "" {
				if len(spans) != 0 {
					t.Fatalf("spans = %v, want none", spans)
				}
				return
			}
			if len(spans) == 0 || spans[0].Kind != tc.kind {
				t.Fatalf("spans = %+v, want kind %s", spans, tc.kind)
			}
			if strings.Contains(got, tc.in) {
				t.Fatal("redacted output still contains the original")
			}
		})
	}
}