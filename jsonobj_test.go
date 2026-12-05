package main

import "testing"

func TestObjectKeepsKeyOrderAndRawValues(t *testing.T) {
	in := `{"b": 1, "a": {"x": [1, 2]}, "c": "<&>"}`
	o, err := parseObject([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"b":1,"a":{"x":[1,2]},"c":"<&>"}`
	if got := string(o.compact()); got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestObjectSetAppendsNewKeyAndReplacesOld(t *testing.T) {
	o, _ := parseObject([]byte(`{"a":1,"b":2}`))
	o.set("a", []byte(`9`))
	o.set("z", []byte(`"new"`))
	if got := string(o.compact()); got != `{"a":9,"b":2,"z":"new"}` {
		t.Fatalf("got %s", got)
	}
}

func TestObjectDelete(t *testing.T) {
	o, _ := parseObject([]byte(`{"a":1,"b":2}`))
	o.delete("a")
	if got := string(o.compact()); got != `{"b":2}` {
		t.Fatalf("got %s", got)
	}
}

func TestParseObjectRejectsNonObjectsAndTrailingJunk(t *testing.T) {
	for _, in := range []string{`[1]`, `"x"`, `{"a":1} extra`, `{"a":`, ``} {
		if _, err := parseObject([]byte(in)); err == nil {
			t.Errorf("want an error for %q", in)
		}
	}
}
