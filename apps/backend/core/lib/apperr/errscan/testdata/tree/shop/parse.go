package shop

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/google/uuid"
)

// A parser's error handed on with no class, in every shape it takes
func quantity(raw string) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("quantity: %w", err) // wrapped
	}
	return n, nil
}

func productID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, err // as it came
	}
	return id, nil
}

func orderID(raw string) (uuid.UUID, error) {
	return uuid.Parse(raw) // returned straight through
}

func settings(raw []byte, into any) error {
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%w: %w", ErrNotFound, err) // beside a sentinel, which answers for it
	}
	return nil
}

func body(r io.Reader, into any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("body: %w", err)
	}
	return json.NewDecoder(r).Decode(into)
}

func token(raw string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("token: %w", err)
	}
	return b, nil
}

func refuse(what string, err error) error { return ErrNotFound }

// None of these is a parser's error handed on with no class
func classified(raw string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, refuse("when", err) // given a class by whatever the package classifies with
	}
	if _, err := strconv.Atoi(raw); err != nil {
		if err := settings(nil, nil); err != nil {
			return time.Time{}, err // another error under the same name
		}
		return t, nil // swallowed
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	_ = n
	if err == nil { // not a failure branch
		return t, nil
	}
	return t, nil
}
