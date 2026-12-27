package chatbot

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestPick(t *testing.T) {
	var doc any
	if err := json.Unmarshal([]byte(`{"data": {"customer": {"name": "Mehta", "id": 7},
		"items": [{"url": "https://a/1.jpg", "tags": ["x"]}, {"url": "https://a/2.jpg"}, {"title": "no url"}],
		"groups": [{"photos": [{"url": "g1"}, {"url": "g2"}]}, {"photos": [{"url": "g3"}]}]}}`), &doc); err != nil {
		t.Fatal(err)
	}
	cases := map[string]any{
		"data.customer.name":           "Mehta",
		"data.customer.id":             float64(7),
		"data.items.0.url":             "https://a/1.jpg",
		"data.items[1].url":            "https://a/2.jpg",
		"data.items[*].url":            []any{"https://a/1.jpg", "https://a/2.jpg"},
		"data.items.*.url":             []any{"https://a/1.jpg", "https://a/2.jpg"},
		"data.groups[*].photos[*].url": []any{"g1", "g2", "g3"},
		"data.nothing":                 nil,
		"data.items.9.url":             nil,
	}
	for path, want := range cases {
		if got := pick(doc, path); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %#v, want %#v", path, got, want)
		}
	}
	if got := text(pick(doc, "data.customer")); got != `{"id":7,"name":"Mehta"}` {
		t.Errorf("object as text: %s", got)
	}
	if got := list(pick(doc, "data.items[*].url")); len(got) != 2 {
		t.Errorf("list: %v", got)
	}
}
