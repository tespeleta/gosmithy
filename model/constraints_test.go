package model_test

import (
	"testing"

	"github.com/tespeleta/gosmithy/model"
)

func TestEffectiveConstraintsMemberOverridesShape(t *testing.T) {
	m := assembleSources(t, `$version: "2.0"
namespace example

@length(min: 2, max: 10)
@pattern("^[a-z]+$")
string Name

@range(min: 1, max: 5)
integer Count

@length(min: 1, max: 3)
list Tags {
    member: String
}

structure In {
    @length(min: 4, max: 6)
    @pattern("^[A-Z]+$")
    name: Name

    count: Count

    @uniqueItems
    tags: Tags
}
`)

	in, ok := m.Shape(model.MustShapeID("example#In"))
	if !ok {
		t.Fatal("In shape not found")
	}

	name, ok := in.GetMember("name")
	if !ok {
		t.Fatal("name member not found")
	}
	nameTarget, _ := m.Shape(name.Target)
	c := model.EffectiveConstraints(m, name, nameTarget)
	if c.LengthMin == nil || *c.LengthMin != 4 || c.LengthMax == nil || *c.LengthMax != 6 {
		t.Errorf("name length = %v..%v, want 4..6", c.LengthMin, c.LengthMax)
	}
	if c.Pattern == nil || *c.Pattern != "^[A-Z]+$" {
		t.Errorf("name pattern = %v, want member pattern", c.Pattern)
	}

	count, ok := in.GetMember("count")
	if !ok {
		t.Fatal("count member not found")
	}
	countTarget, _ := m.Shape(count.Target)
	c = model.EffectiveConstraints(m, count, countTarget)
	if c.RangeMin == nil || c.RangeMin.Text != "1" || c.RangeMin.Value == nil || *c.RangeMin.Value != 1 {
		t.Errorf("count range min = %+v, want inherited 1", c.RangeMin)
	}
	if c.RangeMax == nil || c.RangeMax.Text != "5" {
		t.Errorf("count range max = %+v, want inherited 5", c.RangeMax)
	}

	tags, ok := in.GetMember("tags")
	if !ok {
		t.Fatal("tags member not found")
	}
	tagsTarget, _ := m.Shape(tags.Target)
	c = model.EffectiveConstraints(m, tags, tagsTarget)
	if !c.UniqueItems {
		t.Error("tags uniqueItems = false, want true from member")
	}
	if c.LengthMin == nil || *c.LengthMin != 1 || c.LengthMax == nil || *c.LengthMax != 3 {
		t.Errorf("tags length = %v..%v, want inherited 1..3", c.LengthMin, c.LengthMax)
	}
}

func TestEffectiveConstraintsKeepsExactRangeText(t *testing.T) {
	m := assembleSources(t, `$version: "2.0"
namespace example

@range(min: 123456789012345678901234567890)
bigInteger Big
`)
	shape, ok := m.Shape(model.MustShapeID("example#Big"))
	if !ok {
		t.Fatal("Big shape not found")
	}
	c := model.EffectiveConstraints(m, nil, shape)
	if c.RangeMin == nil || c.RangeMin.Text != "123456789012345678901234567890" {
		t.Fatalf("range min = %+v, want the exact lexeme", c.RangeMin)
	}
}

func TestEffectiveConstraintsResolvesMemberTarget(t *testing.T) {
	m := assembleSources(t, `$version: "2.0"
namespace example

@range(min: 7)
integer Seven

structure In {
    value: Seven
}
`)
	in, _ := m.Shape(model.MustShapeID("example#In"))
	member, _ := in.GetMember("value")
	c := model.EffectiveConstraints(m, member, nil)
	if c.RangeMin == nil || c.RangeMin.Text != "7" {
		t.Fatalf("range min = %+v, want 7 resolved from the member target", c.RangeMin)
	}
}
