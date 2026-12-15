package api

import "testing"

func TestEnvSliceToMapSplitsOnlyFirstEquals(t *testing.T) {
	got := envSliceToMap([]string{"A=one=two", "EMPTY", "=skip", "A=last"})
	if len(got) != 2 || got["A"] != "last" || got["EMPTY"] != "" {
		t.Fatalf("env map = %#v", got)
	}
}

func TestSameEnvAndChangedKeys(t *testing.T) {
	oldEnv := map[string]string{"KEEP": "same", "CHANGE": "before", "REMOVE": "gone"}
	newEnv := map[string]string{"KEEP": "same", "CHANGE": "after", "ADD": "new"}
	if sameEnv(oldEnv, newEnv) {
		t.Fatal("different environments compared equal")
	}
	got := changedEnvKeys(oldEnv, newEnv)
	want := []string{"ADD", "CHANGE", "REMOVE"}
	if len(got) != len(want) {
		t.Fatalf("changed keys = %#v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("changed keys = %#v, want %#v", got, want)
		}
	}
	if !sameEnv(map[string]string{}, map[string]string{}) {
		t.Fatal("empty environments should match")
	}
}

func TestValidateEnvRequest(t *testing.T) {
	if err := validateEnvRequest(map[string]string{"PATH": "/bin", "X": "a=b"}); err != nil {
		t.Fatalf("valid env rejected: %v", err)
	}
	for name, env := range map[string]map[string]string{
		"leading space":  {" KEY": "value"},
		"equals in name": {"A=B": "value"},
		"nul":            {"A": "value\x00"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateEnvRequest(env); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
