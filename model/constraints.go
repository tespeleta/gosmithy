package model

// RangeBound is one bound of a @range trait.
// Text is the exact number lexeme from the model.
// Value is the float64 form, or nil when the lexeme does not fit.
type RangeBound struct {
	Text  string
	Value *float64
}

// Constraints is the effective set of constraint traits for a shape or member.
// A nil bound means the constraint is absent.
type Constraints struct {
	LengthMin   *int
	LengthMax   *int
	RangeMin    *RangeBound
	RangeMax    *RangeBound
	Pattern     *string
	UniqueItems bool
}

// EffectiveConstraints returns the constraints that apply to target.
// Constraints on member override those on target.
// A nil target is resolved from member when m is provided.
func EffectiveConstraints(m *Model, member, target *Shape) Constraints {
	if target == nil && member != nil && m != nil {
		target, _ = m.Shape(member.Target)
	}

	var c Constraints
	if shape := constraintOwner(member, target, TraitLength); shape != nil {
		c.LengthMin, c.LengthMax, _ = shape.Length()
	}
	if shape := constraintOwner(member, target, TraitRange); shape != nil {
		c.RangeMin, c.RangeMax = rangeBounds(shape)
	}
	if shape := constraintOwner(member, target, TraitPattern); shape != nil {
		if pattern, ok := shape.Pattern(); ok {
			c.Pattern = &pattern
		}
	}
	if (member != nil && member.HasTrait(TraitUniqueItems)) ||
		(target != nil && target.HasTrait(TraitUniqueItems)) {
		c.UniqueItems = true
	}
	return c
}

// constraintOwner returns the member when it declares trait, otherwise target.
func constraintOwner(member, target *Shape, trait ShapeID) *Shape {
	if member != nil && member.HasTrait(trait) {
		return member
	}
	if target != nil && target.HasTrait(trait) {
		return target
	}
	return nil
}

// rangeBounds converts a @range trait into its effective bounds.
func rangeBounds(shape *Shape) (min, max *RangeBound) {
	textMin, textMax, _ := shape.RangeBounds()
	minFloat, maxFloat, _ := shape.Range()
	return newRangeBound(textMin, minFloat), newRangeBound(textMax, maxFloat)
}

func newRangeBound(text *string, value *float64) *RangeBound {
	if text == nil {
		return nil
	}
	return &RangeBound{Text: *text, Value: value}
}
