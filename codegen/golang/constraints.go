package golang

import (
	"fmt"
	"math"
	"math/big"
	"strconv"

	"github.com/tespeleta/gosmithy/model"
)

// constraintsFor returns the constraints that apply to a member or shape.
// Range bounds that do not fit a float64 are skipped for non-big numeric types.
func (g *generator) constraintsFor(member, target *model.Shape) model.Constraints {
	c := model.EffectiveConstraints(g.m, member, target)
	if target == nil && member != nil {
		target, _ = g.m.Shape(member.Target)
	}
	if target == nil || target.Type == model.TypeBigInteger || target.Type == model.TypeBigDecimal {
		return c
	}
	// A non-representable float bound is skipped instead of emitted as a bad constant.
	c.RangeMin = representableBound(c.RangeMin)
	c.RangeMax = representableBound(c.RangeMax)
	return c
}

// representableBound drops a bound that has no float64 form.
func representableBound(bound *model.RangeBound) *model.RangeBound {
	if bound == nil || bound.Value == nil {
		return nil
	}
	return bound
}

// hasApplicable reports whether any effective constraint applies to target.
func hasApplicable(c model.Constraints, target *model.Shape) bool {
	if target == nil {
		return false
	}
	switch target.Type {
	case model.TypeString:
		return c.LengthMin != nil || c.LengthMax != nil || c.Pattern != nil
	case model.TypeBlob:
		return c.LengthMin != nil || c.LengthMax != nil
	case model.TypeList, model.TypeSet:
		return c.LengthMin != nil || c.LengthMax != nil || c.UniqueItems
	case model.TypeMap:
		return c.LengthMin != nil || c.LengthMax != nil
	case model.TypeByte, model.TypeShort, model.TypeInteger, model.TypeLong,
		model.TypeFloat, model.TypeDouble, model.TypeBigInteger, model.TypeBigDecimal:
		return c.RangeMin != nil || c.RangeMax != nil
	default:
		return false
	}
}

// memberOverrides reports whether member declares a constraint applicable to
// target. If it does, the target validator's shape-level constraints must not
// be used wholesale; the generator applies effective constraints inline and
// walks the collection contents itself.
func (g *generator) memberOverrides(member, target *model.Shape) bool {
	if member == nil || target == nil {
		return false
	}
	if member.HasTrait(model.TraitLength) {
		switch target.Type {
		case model.TypeString, model.TypeBlob, model.TypeList, model.TypeSet, model.TypeMap:
			return true
		}
	}
	if member.HasTrait(model.TraitRange) {
		switch target.Type {
		case model.TypeByte, model.TypeShort, model.TypeInteger, model.TypeLong,
			model.TypeFloat, model.TypeDouble, model.TypeBigInteger, model.TypeBigDecimal:
			return true
		}
	}
	if member.HasTrait(model.TraitPattern) && target.Type == model.TypeString {
		return true
	}
	if member.HasTrait(model.TraitUniqueItems) {
		switch target.Type {
		case model.TypeList, model.TypeSet:
			return true
		}
	}
	return false
}

func lengthNoun(target *model.Shape) (quantity, unit string) {
	switch target.Type {
	case model.TypeString:
		return "length", "character"
	case model.TypeBlob:
		return "length", "byte"
	default:
		return "size", "item"
	}
}

func lengthExpression(target *model.Shape, expr string) (string, bool) {
	switch target.Type {
	case model.TypeString:
		return "utf8.RuneCountInString(" + expr + ")", true
	case model.TypeBlob, model.TypeList, model.TypeSet, model.TypeMap:
		return "len(" + expr + ")", true
	default:
		return "", false
	}
}

func plural(n int, singular string) string {
	if n == 1 {
		return singular
	}
	return singular + "s"
}

func lengthMessage(min bool, n int, unit string) string {
	if min {
		return fmt.Sprintf("must be at least %d %s", n, plural(n, unit))
	}
	return fmt.Sprintf("must be at most %d %s", n, plural(n, unit))
}

// rangeCondition renders the comparison for one @range bound.
func rangeCondition(target *model.Shape, expr string, bound *model.RangeBound, min bool) (string, error) {
	op := ">"
	if min {
		op = "<"
	}
	switch target.Type {
	case model.TypeByte, model.TypeShort, model.TypeInteger, model.TypeLong:
		if bound.Value == nil {
			return "", fmt.Errorf("@range bound %q is not representable", bound.Text)
		}
		if isIntegral(*bound.Value) && *bound.Value >= math.MinInt64 && *bound.Value <= math.MaxInt64 {
			// Compare in int64 so a bound outside the Go type's range does not
			// produce an overflow in the generated constant expression.
			return fmt.Sprintf("int64(%s) %s %d", expr, op, int64(*bound.Value)), nil
		}
		literal, err := float64Literal(*bound.Value)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("float64(%s) %s %s", expr, op, literal), nil
	case model.TypeFloat:
		if bound.Value == nil {
			return "", fmt.Errorf("@range bound %q is not representable", bound.Text)
		}
		literal, err := float32Literal(*bound.Value)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s %s float32(%s)", expr, op, literal), nil
	case model.TypeDouble:
		if bound.Value == nil {
			return "", fmt.Errorf("@range bound %q is not representable", bound.Text)
		}
		literal, err := float64Literal(*bound.Value)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s %s %s", expr, op, literal), nil
	case model.TypeBigInteger:
		literal, err := bigIntegerLiteral(bound.Text)
		if err != nil {
			return "", err
		}
		helper := "bigIntGreater"
		if min {
			helper = "bigIntLess"
		}
		return fmt.Sprintf("%s(%s, %s)", helper, expr, quoted(literal)), nil
	case model.TypeBigDecimal:
		helper := "decimalGreater"
		if min {
			helper = "decimalLess"
		}
		return fmt.Sprintf("%s(%s, Decimal(%s))", helper, expr, quoted(bound.Text)), nil
	default:
		return "", fmt.Errorf("range constraints on %s shapes are not supported", target.Type)
	}
}

// bigIntegerLiteral normalizes a Smithy number lexeme to an exact base-10
// integer literal. Fractional bounds on bigInteger are rejected by model
// validation; this guards codegen independently.
func bigIntegerLiteral(text string) (string, error) {
	r, ok := new(big.Rat).SetString(text)
	if !ok {
		return "", fmt.Errorf("invalid @range bound %q", text)
	}
	if !r.IsInt() {
		return "", fmt.Errorf("@range bound %q is not an integer", text)
	}
	return r.Num().String(), nil
}

func rangeMessage(target *model.Shape, bound *model.RangeBound, min bool) string {
	relation := "less than or equal to"
	if min {
		relation = "greater than or equal to"
	}
	switch target.Type {
	case model.TypeBigInteger, model.TypeBigDecimal:
		return "must be " + relation + " " + bound.Text
	default:
		return "must be " + relation + " " + formatRangeFloat(*bound.Value)
	}
}

func isIntegral(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v == math.Trunc(v)
}

func float32Literal(v float64) (string, error) {
	f := float32(v)
	if math.IsInf(float64(f), 0) || math.IsNaN(float64(f)) {
		return "", fmt.Errorf("range bound %v is not a finite float32", v)
	}
	return strconv.FormatFloat(float64(f), 'g', -1, 32), nil
}

func float64Literal(v float64) (string, error) {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return "", fmt.Errorf("range bound %v is not a finite float64", v)
	}
	return strconv.FormatFloat(v, 'g', -1, 64), nil
}

func formatRangeFloat(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}
