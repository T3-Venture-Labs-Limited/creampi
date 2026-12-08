package langfuse

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ScoreConfig is one of the project's score configs.
type ScoreConfig struct {
	ID         string
	Name       string
	DataType   string // NUMERIC, CATEGORICAL, BOOLEAN or TEXT
	Min, Max   *float64
	Categories []string
	Archived   bool
}

// Kind is the config's type in words.
func (c ScoreConfig) Kind() string {
	switch c.DataType {
	case "NUMERIC":
		switch {
		case c.Min != nil && c.Max != nil:
			return fmt.Sprintf("number %s–%s", num(*c.Min), num(*c.Max))
		case c.Min != nil:
			return fmt.Sprintf("number from %s", num(*c.Min))
		case c.Max != nil:
			return fmt.Sprintf("number up to %s", num(*c.Max))
		}
		return "number"
	case "CATEGORICAL":
		return strings.Join(c.Categories, " / ")
	case "BOOLEAN":
		return "yes / no"
	}
	return "text"
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// Value is a score's value as the API wants it: a number for numeric and boolean scores, a string for the rest.
type Value struct {
	Number *float64
	Text   string
}

// DefaultConfig is what the window offers when the project has no configs: one yes-or-no score.
func DefaultConfig() ScoreConfig { return ScoreConfig{Name: "user_feedback", DataType: "BOOLEAN"} }

// Parse checks what the user typed against the config, before anything is sent, and says plainly what is wrong.
func (c ScoreConfig) Parse(in string) (Value, error) {
	in = strings.TrimSpace(in)
	switch c.DataType {
	case "NUMERIC":
		f, err := strconv.ParseFloat(in, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return Value{}, fmt.Errorf("%s needs a number", c.Name)
		}
		switch {
		case c.Min != nil && c.Max != nil && (f < *c.Min || f > *c.Max):
			return Value{}, fmt.Errorf("the value must be between %s and %s", num(*c.Min), num(*c.Max))
		case c.Min != nil && f < *c.Min:
			return Value{}, fmt.Errorf("the value must be at least %s", num(*c.Min))
		case c.Max != nil && f > *c.Max:
			return Value{}, fmt.Errorf("the value must be at most %s", num(*c.Max))
		}
		return Value{Number: &f}, nil
	case "CATEGORICAL":
		for _, cat := range c.Categories {
			if strings.EqualFold(cat, in) {
				return Value{Text: cat}, nil
			}
		}
		return Value{}, fmt.Errorf("%s is one of: %s", c.Name, strings.Join(c.Categories, ", "))
	case "BOOLEAN":
		var f float64
		switch strings.ToLower(in) {
		case "yes", "y", "true", "1":
			f = 1
		case "no", "n", "false", "0":
			f = 0
		default:
			return Value{}, fmt.Errorf("%s is yes or no", c.Name)
		}
		return Value{Number: &f}, nil
	}
	if in == "" {
		return Value{}, fmt.Errorf("%s needs some text", c.Name)
	}
	return Value{Text: in}, nil
}

// Show is a value for the screen.
func (c ScoreConfig) Show(v Value) string {
	if c.DataType == "BOOLEAN" && v.Number != nil {
		if *v.Number >= 0.5 {
			return "yes"
		}
		return "no"
	}
	if v.Number != nil {
		return num(*v.Number)
	}
	return v.Text
}

// ScoreID is the id a score is saved under: the same for the same person, trace and config, so saving again replaces it, and
// different for another person, so theirs is left as it is. It is hashed, so no name or trace id needs to fit a rule.
func ScoreID(traceID, config, annotator string) string {
	sum := sha256.Sum256([]byte("creampi\x00" + traceID + "\x00" + config + "\x00" + annotator))
	return "creampi-" + hex.EncodeToString(sum[:])[:32]
}

// NewAnnotator makes the name a person's scores are saved under when none is set: the login name and four random hex digits, so two
// people with the same login name on different machines do not replace each other's scores.
func NewAnnotator(login string) string {
	var b [2]byte
	_, _ = rand.Read(b[:])
	login = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		}
		return -1
	}, login)
	if login == "" {
		login = "user"
	}
	return login + "-" + hex.EncodeToString(b[:])
}
