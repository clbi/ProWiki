package items

import (
	"fmt"
	"math"
	"strings"

	"github.com/clbi/prowiki/internal/identity"
)

// Scoring models for discovery (spec 5.1). Each model names the inputs it
// needs; a type maps every input to one of its number or rating fields.
var ScoringModels = map[string][]string{
	"rice":         {"reach", "impact", "confidence", "effort"},
	"ice":          {"impact", "confidence", "ease"},
	"value_effort": {"value", "effort"},
	"weighted":     nil, // criteria with weights instead of fixed inputs
}

// Scoring is an item type's scoring model.
type Scoring struct {
	Model string `json:"model"`
	// Inputs maps the model's inputs to field keys.
	Inputs map[string]string `json:"inputs,omitempty"`
	// Criteria are used by the weighted model: score = sum(weight * value).
	// A negative weight counts against the idea (cost, risk).
	Criteria []Criterion `json:"criteria,omitempty"`
	// Matrix axes for the portfolio view, as field keys. Defaults depend on
	// the model (effort or ease across, impact or value up).
	MatrixX string `json:"matrixX,omitempty"`
	MatrixY string `json:"matrixY,omitempty"`
}

// Criterion is one weighted criterion.
type Criterion struct {
	Field  string  `json:"field"`
	Weight float64 `json:"weight"`
}

func (s *Scoring) validate(fields []FieldDef) error {
	inputs, ok := ScoringModels[s.Model]
	if !ok {
		return fmt.Errorf("%w: scoring model must be rice, ice, value_effort or weighted", identity.ErrInvalid)
	}
	numeric := map[string]bool{}
	for _, f := range fields {
		if f.Type == "number" || f.Type == "rating" {
			numeric[f.Key] = true
		}
	}
	need := func(what, key string) error {
		if !numeric[key] {
			return fmt.Errorf("%w: scoring %s needs a number or rating field, %q is not one", identity.ErrInvalid, what, key)
		}
		return nil
	}
	if s.Model == "weighted" {
		s.Inputs = nil
		if len(s.Criteria) == 0 {
			return fmt.Errorf("%w: weighted scoring needs at least one criterion", identity.ErrInvalid)
		}
		for _, c := range s.Criteria {
			if err := need("criterion", c.Field); err != nil {
				return err
			}
			if c.Weight == 0 || math.IsNaN(c.Weight) || math.IsInf(c.Weight, 0) {
				return fmt.Errorf("%w: criterion %q needs a non-zero weight", identity.ErrInvalid, c.Field)
			}
		}
	} else {
		s.Criteria = nil
		if s.Inputs == nil {
			s.Inputs = map[string]string{}
		}
		for _, in := range inputs {
			if s.Inputs[in] == "" {
				s.Inputs[in] = in // default: a field with the same key
			}
			if err := need(in, s.Inputs[in]); err != nil {
				return err
			}
		}
		for k := range s.Inputs {
			if !contains(inputs, k) {
				delete(s.Inputs, k)
			}
		}
	}
	if s.MatrixX == "" && s.MatrixY == "" {
		s.MatrixX, s.MatrixY = s.defaultAxes()
	}
	for _, k := range []string{s.MatrixX, s.MatrixY} {
		if k != "" {
			if err := need("matrix axis", k); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Scoring) defaultAxes() (string, string) {
	switch s.Model {
	case "rice":
		return s.Inputs["effort"], s.Inputs["impact"]
	case "ice":
		return s.Inputs["ease"], s.Inputs["impact"]
	case "value_effort":
		return s.Inputs["effort"], s.Inputs["value"]
	}
	return "", ""
}

// Score calculates an item's score, or nil when an input is missing or the
// result is undefined (such as zero effort).
func (s *Scoring) Score(values map[string]any) *float64 {
	if s == nil {
		return nil
	}
	get := func(key string) (float64, bool) {
		switch v := values[key].(type) {
		case float64:
			return v, true
		case int:
			return float64(v), true
		case int64:
			return float64(v), true
		}
		return 0, false
	}
	in := func(name string) (float64, bool) { return get(s.Inputs[name]) }
	var score float64
	switch s.Model {
	case "rice":
		r, ok1 := in("reach")
		i, ok2 := in("impact")
		c, ok3 := in("confidence")
		e, ok4 := in("effort")
		if !ok1 || !ok2 || !ok3 || !ok4 || e <= 0 {
			return nil
		}
		score = r * i * (c / 100) / e
	case "ice":
		i, ok1 := in("impact")
		c, ok2 := in("confidence")
		e, ok3 := in("ease")
		if !ok1 || !ok2 || !ok3 {
			return nil
		}
		score = i * c * e
	case "value_effort":
		v, ok1 := in("value")
		e, ok2 := in("effort")
		if !ok1 || !ok2 || e <= 0 {
			return nil
		}
		score = v / e
	case "weighted":
		for _, c := range s.Criteria {
			v, ok := get(c.Field)
			if !ok {
				return nil
			}
			score += c.Weight * v
		}
	default:
		return nil
	}
	if math.IsNaN(score) || math.IsInf(score, 0) {
		return nil
	}
	score = math.Round(score*100) / 100
	return &score
}

// usesField reports whether the scoring model reads the field.
func (s *Scoring) usesField(key string) bool {
	if s == nil {
		return false
	}
	for _, v := range s.Inputs {
		if v == key {
			return true
		}
	}
	for _, c := range s.Criteria {
		if c.Field == key {
			return true
		}
	}
	return false
}

// Field groups.
const GroupScreening = "screening"

func validateFieldExtras(f *FieldDef) error {
	f.Group = strings.TrimSpace(f.Group)
	if f.Group != "" && f.Group != GroupScreening {
		return fmt.Errorf("%w: field group must be empty or screening", identity.ErrInvalid)
	}
	f.CreatesType = strings.ToLower(strings.TrimSpace(f.CreatesType))
	f.CreatesTitle = strings.TrimSpace(f.CreatesTitle)
	if f.CreatesType != "" && f.Type != "yes_no" {
		return fmt.Errorf("%w: only yes/no fields can create follow-up items", identity.ErrInvalid)
	}
	if f.CreatesType == "" {
		f.CreatesTitle = ""
	} else if f.CreatesTitle == "" {
		f.CreatesTitle = f.Name + ": {{title}}"
	}
	if len(f.CreatesTitle) > 200 {
		return fmt.Errorf("%w: follow-up title template is too long", identity.ErrInvalid)
	}
	return nil
}
