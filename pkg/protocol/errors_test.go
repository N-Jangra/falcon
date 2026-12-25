package protocol

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestDecodeShortInput(t *testing.T) {
	for input, want := range map[string]error{
		"":                     io.EOF,
		"\x00\x00":             ErrIncompleteFrame,
		"\x00\x00\x00\x00\x05": ErrIncompleteFrame,
	} {
		if _, err := Decode(bytes.NewReader([]byte(input))); !errors.Is(err, want) {
			t.Errorf("%q: got %v, want %v", input, err, want)
		}
	}
}

func TestEmptyPayloadAndMustEncode(t *testing.T) {
	msg, err := Decode(bytes.NewReader(MustEncode(Message{Type: MsgOpen})))
	if err != nil || msg.Type != MsgOpen || len(msg.Payload) != 0 {
		t.Fatalf("%+v %v", msg, err)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("no panic for an oversized frame")
		}
	}()
	MustEncode(Message{Payload: make([]byte, maxPayload+1)})
}
