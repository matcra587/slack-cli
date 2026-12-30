package blockkit

import (
	"encoding/json"
	"strings"
	"testing"

	slackgo "github.com/slack-go/slack"
)

func TestShowCarousel(t *testing.T) {
	block, err := newCarousel(`[{"title":"First"},{"body":"Second"}]`, "")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(block)
	if err != nil {
		t.Fatal(err)
	}
	var decoded slackgo.CarouselBlock
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := validateCarousel(decoded); err != nil {
		t.Fatal(err)
	}
	if got := carouselPlain(decoded); got != "First\nSecond" {
		t.Fatal(got)
	}
	for _, input := range []string{`[]`, `[{"actions":[]}]`, `[{"subtitle":"Only"}]`, "[" + strings.Repeat(`{"title":"A"},`, 10) + `{"title":"B"}]`} {
		if _, err := newCarousel(input, ""); err == nil {
			t.Fatal(input)
		}
	}
	if _, err := newCarousel(`[{"title":"A"}]`, "Extra"); err == nil {
		t.Fatal("accepted extra title")
	}
	decoded.Elements[0] = nil
	if validateCarousel(decoded) == nil {
		t.Fatal("accepted null card")
	}
}
