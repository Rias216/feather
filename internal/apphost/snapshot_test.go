package apphost

import (
	"strings"
	"testing"
)

func TestCompactSelectorsMatchTheCaseInsensitiveNativeResolver(t *testing.T) {
	elements := []UIElement{
		{ID: "apply", Name: "Save", Type: "Button", Ref: "ref:w:1"},
		{ID: "other", Name: "APPLY", Type: "Text", Ref: "ref:w:2"},
		{ID: "another", Name: "save", Type: "Button", Ref: "ref:w:3"},
	}
	text := compactSnapshotText(elements[:1], elements)
	if !strings.Contains(text, `target="ref:w:1"`) {
		t.Fatalf("advertised an ambiguous selector: %s", text)
	}
	unique := []UIElement{{ID: "Editor", Name: "editor", Type: "Edit", Ref: "ref:w:4"}}
	if text := compactSnapshotText(unique, unique); !strings.Contains(text, `target="id:Editor"`) {
		t.Fatalf("one control matching both ID/name was counted twice: %s", text)
	}
}

func TestSnapshotOverviewIncludesInputsAndObservedEmptyValues(t *testing.T) {
	elements := []UIElement{
		{Type: "Document", Class: "WindowsForms10.EDIT.app.0.test", ValueKnown: true, Value: "", Enabled: true},
		{Type: "Document", Class: "Chrome_RenderWidgetHostHWND", Name: "Document"},
		{Type: "Button", Name: "Disabled apply", Enabled: false},
		{Type: "Text", Name: "Status"},
	}
	got := filterSnapshot(elements, Request{Overview: true})
	if len(got) != 2 || !strings.Contains(snapshotText(got), `value=""`) {
		t.Fatalf("overview dropped input/disabled control or hid an observed empty value: %+v", got)
	}
	if got := filterSnapshot(elements, Request{Query: "STATUS"}); len(got) != 1 || got[0].Name != "Status" {
		t.Fatalf("case-insensitive filter: %+v", got)
	}
}
