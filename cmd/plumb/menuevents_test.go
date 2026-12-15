package main

import "testing"

func TestDispatchJS(t *testing.T) {
	got := dispatchJS(closeStepEvent)
	want := `window.dispatchEvent(new Event("plumb:close-step"));`
	if got != want {
		t.Fatalf("dispatchJS = %q, want %q", got, want)
	}
}

func TestDispatchJSQuotesTheName(t *testing.T) {
	got := dispatchJS(`a"); alert(1); ("`)
	want := `window.dispatchEvent(new Event("a\"); alert(1); (\""));`
	if got != want {
		t.Fatalf("dispatchJS = %q, want %q", got, want)
	}
}
