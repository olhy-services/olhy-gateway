package plugins

import "testing"

func FuzzTraceparent(f *testing.F) {
	f.Add("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	f.Add("garbage")
	f.Add("00-00000000000000000000000000000000-00f067aa0ba902b7-01")
	f.Fuzz(func(t *testing.T, raw string) {
		traceID, flags, ok := parseTraceparent(raw)
		if ok && (len(traceID) != 32 || len(flags) != 2) {
			t.Fatalf("invalid accepted traceparent: %q", raw)
		}
	})
}

func FuzzValidRequestID(f *testing.F) {
	f.Add("incoming-id")
	f.Add("bad value")
	f.Fuzz(func(t *testing.T, id string) {
		if validRequestID(id) && len(id) > 128 {
			t.Fatal("accepted overlong id")
		}
	})
}
