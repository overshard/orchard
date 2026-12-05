package main

import "testing"

func TestInputInsideLabelIsLabeled(t *testing.T) {
	body := []byte(`<html><body><form><label for="k">Key</label><input id="k">` +
		`<label class="check"><input type="checkbox"> Show</label><input name="bare"></form></body></html>`)
	h, err := parseHTML(body, "https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	got := checkFormInputsUnlabeled(&checkCtx{htmlPages: []*Page{{URL: "https://example.com/", IsHTML: true, HTML: h}}})
	if len(got) != 1 || got[0].Issue != "1 form input(s) without associated label" {
		t.Fatalf("want only the bare input flagged, got %+v", got)
	}
}
