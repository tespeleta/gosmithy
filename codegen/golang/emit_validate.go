package golang

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/tespeleta/gosmithy/idl"
	"github.com/tespeleta/gosmithy/model"
	"github.com/tespeleta/gosmithy/validation"
)

// Stable validation error codes.
const (
	codeRequired         = "required"
	codeStringMinLength  = "string.minLength"
	codeStringMaxLength  = "string.maxLength"
	codeStringPattern    = "string.pattern"
	codeBlobMinLength    = "blob.minLength"
	codeBlobMaxLength    = "blob.maxLength"
	codeListMinItems     = "list.minItems"
	codeListMaxItems     = "list.maxItems"
	codeListUniqueItems  = "list.uniqueItems"
	codeMapMinProperties = "map.minProperties"
	codeMapMaxProperties = "map.maxProperties"
	codeNumberMinimum    = "number.minimum"
	codeNumberMaximum    = "number.maximum"
	codeEnumInvalid      = "enum.invalid"
	codeUnionInvalid     = "union.invalid"
)

func (g *generator) emitValidateFile() ([]byte, error) {
	body := newFileWriter("types", "")
	for _, shape := range g.shapes {
		switch shape.Type {
		case model.TypeStructure:
			if err := g.emitStructValidator(body, shape); err != nil {
				return nil, err
			}
		case model.TypeList, model.TypeSet, model.TypeMap:
			if err := g.emitCollectionValidator(body, shape); err != nil {
				return nil, err
			}
		case model.TypeUnion:
			if err := g.emitUnionValidator(body, shape); err != nil {
				return nil, err
			}
		}
	}

	if err := g.emitConditions(body); err != nil {
		return nil, err
	}
	if g.needsMapContains {
		body.Line("")
		body.Line("func conditionMapContains[M ~map[K]V, K comparable, V any](m M, key K) bool {")
		body.In()
		body.Line("_, ok := m[key]")
		body.Line("return ok")
		body.Out()
		body.Line("}")
	}

	if g.needsBigIntRange {
		body.AddImport("math/big", "")
		body.Line("")
		body.Line("func mustBigInt(value string) *big.Int {")
		body.In()
		body.Line("v, ok := new(big.Int).SetString(value, 10)")
		body.Line("if !ok {")
		body.In()
		body.Line("panic(%s + value)", quoted("smithy: invalid integer range bound: "))
		body.Out()
		body.Line("}")
		body.Line("return v")
		body.Out()
		body.Line("}")
		body.Line("")
		body.Line("func bigIntLess(a *big.Int, bound string) bool {")
		body.In()
		body.Line("if a == nil {")
		body.In()
		body.Line("return false")
		body.Out()
		body.Line("}")
		body.Line("return a.Cmp(mustBigInt(bound)) < 0")
		body.Out()
		body.Line("}")
		body.Line("")
		body.Line("func bigIntGreater(a *big.Int, bound string) bool {")
		body.In()
		body.Line("if a == nil {")
		body.In()
		body.Line("return false")
		body.Out()
		body.Line("}")
		body.Line("return a.Cmp(mustBigInt(bound)) > 0")
		body.Out()
		body.Line("}")
	}
	if g.needsBigDecimalRange {
		body.Line("")
		body.Line("func decimalLess(a, b Decimal) bool {")
		body.In()
		body.Line("cmp, ok := a.Cmp(b)")
		body.Line("return ok && cmp < 0")
		body.Out()
		body.Line("}")
		body.Line("")
		body.Line("func decimalGreater(a, b Decimal) bool {")
		body.In()
		body.Line("cmp, ok := a.Cmp(b)")
		body.Line("return ok && cmp > 0")
		body.Out()
		body.Line("}")
	}

	final := newFileWriter("types", "")
	final.mergeImports(body)
	if len(g.patternOrder) > 0 {
		final.Line("var (")
		final.In()
		for i, pattern := range g.patternOrder {
			final.Line("pattern%d = regexp.MustCompile(%s)", i, quoted(pattern))
		}
		final.Out()
		final.Line(")")
		final.Line("")
	}
	final.body.Write(body.body.Bytes())
	return final.Render()
}

func (g *generator) emitStructValidator(w *fileWriter, shape *model.Shape) error {
	name, ok := g.typeName(shape)
	if !ok {
		return nil
	}
	g.addSmithyImport(w)
	w.Line("// Validate checks the constraints of %s.", name)
	w.Line("func (v *%s) Validate() error {", name)
	w.In()
	w.Line("return v.ValidateWith(nil)")
	w.Out()
	w.Line("}")
	w.Line("")
	w.Line("// ValidateWith checks the constraints of %s using opts.", name)
	w.Line("func (v *%s) ValidateWith(opts *smithy.Options) error {", name)
	w.In()
	w.Line("if v == nil {")
	w.In()
	w.Line("return nil")
	w.Out()
	w.Line("}")
	w.Line("errs := smithy.NewValidationErrors(opts)")
	for _, member := range shape.Members {
		if err := g.emitMemberValidation(w, shape, member); err != nil {
			return err
		}
	}
	w.Line("return errs.Err()")
	w.Out()
	w.Line("}")
	w.Line("")
	return nil
}

func (g *generator) emitMemberValidation(w *fileWriter, container *model.Shape, member *model.Shape) error {
	target, ok := g.m.Shape(member.Target)
	if !ok {
		g.diagnosticAt(validation.Danger, member.Source,
			"Member `%s` targets `%s`, which is not found in the model", member.ID, member.Target)
		return nil
	}
	switch target.Type {
	case model.TypeStructure, model.TypeList, model.TypeSet, model.TypeMap:
		if !g.hasGeneratedValidator(target) {
			g.diagnosticAt(validation.Danger, member.Source,
				"Member `%s` targets `%s`, which has no generated validator", member.ID, target.ID)
		}
	}

	field := "v." + g.fieldName(member)
	path := quoted(member.ID.Member)
	wirePath := quoted(wireMemberName(member))
	required := member.Required()
	valueChecks := g.memberValueChecks(member, target)
	hasNilPresence := g.fieldHasNilPresence(member, target)

	if required && g.requiredPresenceTracked(member, target) {
		// The JSON decoder recorded whether this plain scalar was absent or
		// null; a missing value reports presence instead of running value
		// checks against the zero value.
		missing := "v." + g.missingFieldName(member)
		if !valueChecks {
			w.Line("if %s {", missing)
			w.In()
			w.Line("errs.Add(%s, %s, %s, %s, nil)", path, wirePath, quoted(codeRequired), quoted("is required"))
			w.Out()
			w.Line("}")
			return nil
		}
		w.Line("if %s {", missing)
		w.In()
		w.Line("errs.Add(%s, %s, %s, %s, nil)", path, wirePath, quoted(codeRequired), quoted("is required"))
		w.Out()
		w.Line("} else {")
		w.In()
		err := g.emitMemberValue(w, member, target, field, path, wirePath)
		w.Out()
		w.Line("}")
		return err
	}

	if required && !valueChecks {
		if hasNilPresence {
			w.Line("if %s == nil {", field)
			w.In()
			w.Line("errs.Add(%s, %s, %s, %s, nil)", path, wirePath, quoted(codeRequired), quoted("is required"))
			w.Out()
			w.Line("}")
		}
		return nil
	}
	if !required && !valueChecks {
		return nil
	}

	opened := true
	switch {
	case required && hasNilPresence:
		w.Line("if %s == nil {", field)
		w.In()
		w.Line("errs.Add(%s, %s, %s, %s, nil)", path, wirePath, quoted(codeRequired), quoted("is required"))
		w.Out()
		w.Line("} else {")
	case required:
		// A required value with no nil or recorded presence to check; the
		// value checks still run.
		opened = false
	case g.optionalFor(member, target):
		w.Line("if %s.HasValue() {", field)
	case hasNilPresence:
		w.Line("if %s != nil {", field)
	default:
		return nil
	}
	if opened {
		w.In()
	}
	err := g.emitMemberValue(w, member, target, field, path, wirePath)
	if opened {
		w.Out()
		w.Line("}")
	}
	return err
}

// fieldHasNilPresence reports whether field is a pointer or nilable value that
// can be compared with nil. Required plain scalars and Optional wrappers are
// not nil-checkable.
func (g *generator) fieldHasNilPresence(member, target *model.Shape) bool {
	if g.optionalFor(member, target) || g.fieldIsPlainValue(member, target) {
		return false
	}
	return true
}

func (g *generator) fieldValueExpr(member, target *model.Shape, field string) string {
	switch {
	case g.optionalFor(member, target):
		return field + ".MustValue()"
	case g.fieldIsPlainValue(member, target):
		return field
	case fieldHasPointerWrapper(target):
		return "*" + field
	default:
		return field
	}
}

// memberValueChecks reports whether emitMemberValue will emit anything for a
// member after the presence check.
func (g *generator) memberValueChecks(member, target *model.Shape) bool {
	switch target.Type {
	case model.TypeStructure, model.TypeList, model.TypeSet, model.TypeMap, model.TypeUnion:
		return g.hasGeneratedValidator(target)
	default:
		return isEnumLike(target) || hasApplicable(g.constraintsFor(member, target), target)
	}
}
func (g *generator) emitMemberValue(w *fileWriter, member, target *model.Shape, expr, path, wirePath string) error {
	switch target.Type {
	case model.TypeList, model.TypeSet, model.TypeMap:
		if !g.hasGeneratedValidator(target) {
			g.diagnosticAt(validation.Danger, member.Source,
				"Member `%s` targets `%s`, which has no generated validator", member.ID, target.ID)
			return nil
		}
		if g.memberOverrides(member, target) {
			c := g.constraintsFor(member, target)
			if err := g.emitConstraintChecks(w, target, c, expr, path, wirePath); err != nil {
				return err
			}
			w.Line("%s.validateContents(&errs, %s, %s)", expr, path, wirePath)
			return nil
		}
		w.Line("errs.AddNested(%s, %s, %s.ValidateWith(errs.Options()))", path, wirePath, expr)
		return nil
	case model.TypeStructure:
		if !g.hasGeneratedValidator(target) {
			g.diagnosticAt(validation.Danger, member.Source,
				"Member `%s` targets `%s`, which has no generated validator", member.ID, target.ID)
			return nil
		}
		w.Line("errs.AddNested(%s, %s, %s.ValidateWith(errs.Options()))", path, wirePath, expr)
		return nil
	case model.TypeUnion:
		if !g.hasGeneratedValidator(target) {
			g.diagnosticAt(validation.Danger, member.Source,
				"Member `%s` targets `%s`, which has no generated validator", member.ID, target.ID)
			return nil
		}
		w.Line("if u := %s; u != nil {", expr)
		w.In()
		w.Line("errs.AddNested(%s, %s, u.ValidateWith(errs.Options()))", path, wirePath)
		w.Out()
		w.Line("}")
		return nil
	}

	c := g.constraintsFor(member, target)
	hasConstraints := hasApplicable(c, target)
	if !hasConstraints && !isEnumLike(target) {
		return nil
	}
	valueExpr := g.fieldValueExpr(member, target, expr)
	if hasConstraints {
		if err := g.emitConstraintChecks(w, target, c, valueExpr, path, wirePath); err != nil {
			return err
		}
	}
	g.emitEnumMembership(w, target, valueExpr, path, wirePath)
	return nil
}
func (g *generator) emitCollectionValidator(w *fileWriter, shape *model.Shape) error {
	name, ok := g.typeName(shape)
	if !ok {
		return nil
	}
	g.addSmithyImport(w)
	w.Line("// Validate checks the constraints of %s.", name)
	w.Line("func (v %s) Validate() error {", name)
	w.In()
	w.Line("return v.ValidateWith(nil)")
	w.Out()
	w.Line("}")
	w.Line("")
	w.Line("// ValidateWith checks the constraints of %s using opts.", name)
	w.Line("func (v %s) ValidateWith(opts *smithy.Options) error {", name)
	w.In()
	w.Line("errs := smithy.NewValidationErrors(opts)")
	c := g.constraintsFor(nil, shape)
	if err := g.emitConstraintChecks(w, shape, c, "v", quoted(""), quoted("")); err != nil {
		return err
	}
	w.Line("v.validateContents(&errs, \"\", \"\")")
	w.Line("return errs.Err()")
	w.Out()
	w.Line("}")
	w.Line("")

	w.Line("func (v %s) validateContents(errs *smithy.ValidationErrors, prefix, wirePrefix string) {", name)
	w.In()
	if err := g.emitCollectionContents(w, shape); err != nil {
		return err
	}
	w.Out()
	w.Line("}")
	w.Line("")
	return nil
}

func (g *generator) emitCollectionContents(w *fileWriter, shape *model.Shape) error {
	switch shape.Type {
	case model.TypeList, model.TypeSet:
		member, ok := shape.GetMember("member")
		if !ok {
			g.diagnosticAt(validation.Danger, shape.Source, "List `%s` has no member", shape.ID)
			return nil
		}
		target, ok := g.m.Shape(member.Target)
		if !ok {
			g.diagnosticAt(validation.Danger, member.Source,
				"Member `%s` targets `%s`, which is not found in the model", member.ID, member.Target)
			return nil
		}
		if !g.needsElementValidation(member, target) {
			return nil
		}
		w.AddImport("fmt", "")
		w.Line("for i := range v {")
		w.In()
		w.Line("elem := v[i]")
		w.Line("path := fmt.Sprintf(\"%%s[%%d]\", prefix, i)")
		w.Line("wirePath := fmt.Sprintf(\"%%s[%%d]\", wirePrefix, i)")
		sparse := shape.IsSparse()
		if sparse {
			w.Line("if elem != nil {")
			w.In()
		}
		err := g.emitElementValue(w, member, target, "elem", "path", "wirePath", sparse)
		if sparse {
			w.Out()
			w.Line("}")
		}
		w.Out()
		w.Line("}")
		return err
	case model.TypeMap:
		value, ok := shape.GetMember("value")
		if !ok {
			g.diagnosticAt(validation.Danger, shape.Source, "Map `%s` has no value member", shape.ID)
			return nil
		}
		valueTarget, ok := g.m.Shape(value.Target)
		if !ok {
			g.diagnosticAt(validation.Danger, value.Source,
				"Member `%s` targets `%s`, which is not found in the model", value.ID, value.Target)
			return nil
		}
		key, hasKey := shape.GetMember("key")
		var keyTarget *model.Shape
		if hasKey {
			keyTarget, _ = g.m.Shape(key.Target)
		}
		needsValue := g.needsElementValidation(value, valueTarget)
		needsKey := keyTarget != nil && g.needsMapKeyValidation(key, keyTarget)
		if !needsValue && !needsKey {
			return nil
		}
		w.AddImport("fmt", "")
		if needsValue {
			w.Line("for k, elem := range v {")
		} else {
			w.Line("for k := range v {")
		}
		w.In()
		w.Line("path := fmt.Sprintf(\"%%s[%%v]\", prefix, k)")
		w.Line("wirePath := fmt.Sprintf(\"%%s[%%v]\", wirePrefix, k)")
		if needsKey {
			if err := g.emitMapKeyValidation(w, key, keyTarget, "k", "path", "wirePath"); err != nil {
				return err
			}
		}
		if needsValue {
			sparse := shape.IsSparse()
			if sparse {
				w.Line("if elem != nil {")
				w.In()
			}
			err := g.emitElementValue(w, value, valueTarget, "elem", "path", "wirePath", sparse)
			if sparse {
				w.Out()
				w.Line("}")
			}
			if err != nil {
				return err
			}
		}
		w.Out()
		w.Line("}")
		return nil
	default:
		return nil
	}
}

func (g *generator) needsElementValidation(member, target *model.Shape) bool {
	switch target.Type {
	case model.TypeStructure, model.TypeList, model.TypeSet, model.TypeMap, model.TypeUnion:
		return g.hasGeneratedValidator(target)
	default:
		return isEnumLike(target) || hasApplicable(g.constraintsFor(member, target), target)
	}
}
func (g *generator) emitElementValue(w *fileWriter, member, target *model.Shape, expr, path, wirePath string, sparse bool) error {
	switch target.Type {
	case model.TypeStructure:
		if !g.hasGeneratedValidator(target) {
			g.diagnosticAt(validation.Danger, member.Source,
				"Element target `%s` has no generated validator", target.ID)
			return nil
		}
		w.Line("errs.AddNested(%s, %s, %s.ValidateWith(errs.Options()))", path, wirePath, expr)
		return nil
	case model.TypeList, model.TypeSet, model.TypeMap:
		if !g.hasGeneratedValidator(target) {
			g.diagnosticAt(validation.Danger, member.Source,
				"Element target `%s` has no generated validator", target.ID)
			return nil
		}
		if g.memberOverrides(member, target) {
			c := g.constraintsFor(member, target)
			valueExpr := g.elementValueExpr(target, expr, sparse)
			if err := g.emitConstraintChecks(w, target, c, valueExpr, path, wirePath); err != nil {
				return err
			}
			w.Line("%s.validateContents(errs, %s, %s)", expr, path, wirePath)
			return nil
		}
		w.Line("errs.AddNested(%s, %s, %s.ValidateWith(errs.Options()))", path, wirePath, expr)
		return nil
	case model.TypeUnion:
		if !g.hasGeneratedValidator(target) {
			g.diagnosticAt(validation.Danger, member.Source,
				"Element target `%s` has no generated validator", target.ID)
			return nil
		}
		w.Line("if u := %s; u != nil {", expr)
		w.In()
		w.Line("errs.AddNested(%s, %s, u.ValidateWith(errs.Options()))", path, wirePath)
		w.Out()
		w.Line("}")
		return nil
	}

	c := g.constraintsFor(member, target)
	hasConstraints := hasApplicable(c, target)
	if !hasConstraints && !isEnumLike(target) {
		return nil
	}
	valueExpr := g.elementValueExpr(target, expr, sparse)
	if hasConstraints {
		if err := g.emitConstraintChecks(w, target, c, valueExpr, path, wirePath); err != nil {
			return err
		}
	}
	g.emitEnumMembership(w, target, valueExpr, path, wirePath)
	return nil
}
func (g *generator) elementValueExpr(target *model.Shape, expr string, sparse bool) string {
	if !sparse {
		return expr
	}
	switch target.Type {
	case model.TypeBlob, model.TypeDocument, model.TypeBigInteger:
		return expr
	case model.TypeBigDecimal:
		if sparse {
			return "*" + expr
		}
		return expr
	case model.TypeList, model.TypeSet, model.TypeMap:
		if _, named := g.typeNames[target.ID]; named {
			return "*" + expr
		}
		return expr
	default:
		return "*" + expr
	}
}

// emitEnumMembership checks that expr is one of the known values of an enum or
// intEnum target. Membership is a property of the target shape, so it applies
// whether the value arrived as a structure member or a collection element.
func (g *generator) emitEnumMembership(w *fileWriter, target *model.Shape, expr, pathExpr, wirePathExpr string) {
	if !isEnumLike(target) {
		return
	}
	if _, ok := g.typeName(target); !ok {
		return
	}
	w.Line("if !%s.Valid() {", enumValueExpr(expr))
	w.In()
	allowed := enumAllowedValues(g.enumValues(target))
	w.Line("errs.Add(%s, %s, %s, %s, map[string]any{\"values\": %s})",
		pathExpr, wirePathExpr, quoted(codeEnumInvalid), quoted(enumMembershipMessage(allowed)), quoted(allowed))
	w.Out()
	w.Line("}")
}
func enumValueExpr(expr string) string {
	if strings.HasPrefix(expr, "*") {
		return "(" + expr + ")"
	}
	return expr
}

// enumAllowedValues lists the allowed wire values for an enum or intEnum.
func enumAllowedValues(values []enumValue) string {
	allowed := make([]string, 0, len(values))
	for _, value := range values {
		allowed = append(allowed, value.value)
	}
	return strings.Join(allowed, ", ")
}

// enumMembershipMessage renders the default enum membership message.
func enumMembershipMessage(allowed string) string {
	return "must be one of: " + allowed
}

// lengthCodes returns the min and max error codes for a length constraint.
func lengthCodes(target *model.Shape) (min, max string) {
	switch target.Type {
	case model.TypeString:
		return codeStringMinLength, codeStringMaxLength
	case model.TypeBlob:
		return codeBlobMinLength, codeBlobMaxLength
	case model.TypeList, model.TypeSet:
		return codeListMinItems, codeListMaxItems
	case model.TypeMap:
		return codeMapMinProperties, codeMapMaxProperties
	default:
		return "", ""
	}
}

// rangeParamValue returns the bound carried by a number range error.
func rangeParamValue(target *model.Shape, bound *model.RangeBound) string {
	switch target.Type {
	case model.TypeBigInteger, model.TypeBigDecimal:
		return bound.Text
	default:
		return formatRangeFloat(*bound.Value)
	}
}

func (g *generator) emitConstraintChecks(w *fileWriter, target *model.Shape, c model.Constraints, expr, pathExpr, wirePathExpr string) error {
	if target == nil {
		return nil
	}

	if c.LengthMin != nil || c.LengthMax != nil {
		lengthExpr, ok := lengthExpression(target, g.stringValueExpr(target, expr))
		if ok {
			_, unit := lengthNoun(target)
			if target.Type == model.TypeString {
				w.AddImport("unicode/utf8", "")
			}
			codeMin, codeMax := lengthCodes(target)
			if c.LengthMin != nil {
				w.Line("if n := %s; n < %d {", lengthExpr, *c.LengthMin)
				w.In()
				w.Line("errs.Add(%s, %s, %s, %s, map[string]any{\"min\": %d, \"actual\": n})",
					pathExpr, wirePathExpr, quoted(codeMin), quoted(lengthMessage(true, *c.LengthMin, unit)), *c.LengthMin)
				w.Out()
				w.Line("}")
			}
			if c.LengthMax != nil {
				w.Line("if n := %s; n > %d {", lengthExpr, *c.LengthMax)
				w.In()
				w.Line("errs.Add(%s, %s, %s, %s, map[string]any{\"max\": %d, \"actual\": n})",
					pathExpr, wirePathExpr, quoted(codeMax), quoted(lengthMessage(false, *c.LengthMax, unit)), *c.LengthMax)
				w.Out()
				w.Line("}")
			}
		}
	}

	if c.RangeMin != nil {
		switch target.Type {
		case model.TypeBigInteger:
			g.needsBigIntRange = true
		case model.TypeBigDecimal:
			g.needsBigDecimalRange = true
		}
		condition, err := rangeCondition(target, expr, c.RangeMin, true)
		if err != nil {
			return fmt.Errorf("golang: @range on `%s`: %w", target.ID, err)
		}
		w.Line("if %s {", condition)
		w.In()
		w.Line("errs.Add(%s, %s, %s, %s, map[string]any{\"min\": %s})",
			pathExpr, wirePathExpr, quoted(codeNumberMinimum), quoted(rangeMessage(target, c.RangeMin, true)), quoted(rangeParamValue(target, c.RangeMin)))
		w.Out()
		w.Line("}")
	}
	if c.RangeMax != nil {
		switch target.Type {
		case model.TypeBigInteger:
			g.needsBigIntRange = true
		case model.TypeBigDecimal:
			g.needsBigDecimalRange = true
		}
		condition, err := rangeCondition(target, expr, c.RangeMax, false)
		if err != nil {
			return fmt.Errorf("golang: @range on `%s`: %w", target.ID, err)
		}
		w.Line("if %s {", condition)
		w.In()
		w.Line("errs.Add(%s, %s, %s, %s, map[string]any{\"max\": %s})",
			pathExpr, wirePathExpr, quoted(codeNumberMaximum), quoted(rangeMessage(target, c.RangeMax, false)), quoted(rangeParamValue(target, c.RangeMax)))
		w.Out()
		w.Line("}")
	}

	if c.Pattern != nil && target.Type == model.TypeString {
		name, err := g.registerPattern(*c.Pattern, target.ID, target.Source)
		if err != nil {
			return err
		}
		w.AddImport("regexp", "")
		w.Line("if !%s.MatchString(%s) {", name, g.stringValueExpr(target, expr))
		w.In()
		w.Line("errs.Add(%s, %s, %s, %s, map[string]any{\"pattern\": %s})",
			pathExpr, wirePathExpr, quoted(codeStringPattern), quoted("must match pattern `"+*c.Pattern+"`"), quoted(*c.Pattern))
		w.Out()
		w.Line("}")
	}

	if c.UniqueItems && (target.Type == model.TypeList || target.Type == model.TypeSet) {
		w.AddImport("reflect", "")
		w.AddImport("fmt", "")
		w.Line("for i := 0; i < len(%s); i++ {", expr)
		w.In()
		w.Line("for j := i + 1; j < len(%s); j++ {", expr)
		w.In()
		w.Line("if reflect.DeepEqual((%s)[i], (%s)[j]) {", expr, expr)
		w.In()
		w.Line("errs.Add(fmt.Sprintf(\"%%s[%%d]\", %s, i), fmt.Sprintf(\"%%s[%%d]\", %s, i), %s, %s, map[string]any{\"index\": i})",
			pathExpr, wirePathExpr, quoted(codeListUniqueItems), quoted("must contain unique items"))
		w.Line("break")
		w.Out()
		w.Line("}")
		w.Out()
		w.Line("}")
		w.Out()
		w.Line("}")
	}
	return nil
}

// wireMemberName returns the JSON name of a member, falling back to its Smithy name.
func wireMemberName(member *model.Shape) string {
	if jsonName, ok := member.JSONName(); ok && jsonName != "" {
		return jsonName
	}
	return member.ID.Member
}

// unionValueNilable reports whether a union wrapper's Value can be nil.
func unionValueNilable(target *model.Shape) bool {
	switch target.Type {
	case model.TypeStructure, model.TypeList, model.TypeSet, model.TypeMap,
		model.TypeUnion, model.TypeBigInteger, model.TypeDocument:
		return true
	default:
		return false
	}
}

// needsMapKeyValidation reports whether map keys need their own checks.
func (g *generator) needsMapKeyValidation(member, target *model.Shape) bool {
	if isEnumLike(target) {
		if _, ok := g.typeName(target); ok {
			return true
		}
	}
	return hasApplicable(g.constraintsFor(member, target), target)
}

// emitMapKeyValidation checks map keys against key constraints and enum membership.
func (g *generator) emitMapKeyValidation(w *fileWriter, member, target *model.Shape, expr, pathExpr, wirePathExpr string) error {
	c := g.constraintsFor(member, target)
	if hasApplicable(c, target) {
		if err := g.emitConstraintChecks(w, target, c, expr, pathExpr, wirePathExpr); err != nil {
			return err
		}
	}
	if isEnumLike(target) {
		if name, ok := g.typeName(target); ok {
			g.emitEnumMembership(w, target, name+"("+expr+")", pathExpr, wirePathExpr)
		}
	}
	return nil
}

// emitUnionValidator emits Validate and ValidateWith for every union wrapper.
func (g *generator) emitUnionValidator(w *fileWriter, shape *model.Shape) error {
	name, ok := g.typeName(shape)
	if !ok {
		return nil
	}
	g.addSmithyImport(w)
	for _, member := range shape.Members {
		target, ok := g.m.Shape(member.Target)
		if !ok {
			g.diagnosticAt(validation.Danger, member.Source,
				"Member `%s` targets `%s`, which is not found in the model", member.ID, member.Target)
			continue
		}
		wrapper := g.unionWrapperName(shape, name, member)
		w.Line("// Validate checks the constraints of %s.", wrapper)
		w.Line("func (v *%s) Validate() error {", wrapper)
		w.In()
		w.Line("return v.ValidateWith(nil)")
		w.Out()
		w.Line("}")
		w.Line("")
		w.Line("// ValidateWith checks the constraints of %s using opts.", wrapper)
		w.Line("func (v *%s) ValidateWith(opts *smithy.Options) error {", wrapper)
		w.In()
		w.Line("if v == nil {")
		w.In()
		w.Line("return nil")
		w.Out()
		w.Line("}")
		w.Line("errs := smithy.NewValidationErrors(opts)")
		if unionValueNilable(target) {
			w.Line("if v.Value == nil {")
			w.In()
			w.Line("errs.Add(%s, %s, %s, %s, nil)", quoted(""), quoted(""), quoted(codeUnionInvalid), quoted("must be set"))
			w.Line("return errs.Err()")
			w.Out()
			w.Line("}")
		}
		c := g.constraintsFor(member, target)
		valueExpr := "v.Value"
		switch target.Type {
		case model.TypeList, model.TypeSet, model.TypeMap:
			valueExpr = "*v.Value"
		}
		switch target.Type {
		case model.TypeStructure, model.TypeUnion:
			if !g.hasGeneratedValidator(target) {
				g.diagnosticAt(validation.Danger, member.Source,
					"Union member `%s` targets `%s`, which has no generated validator", member.ID, target.ID)
				break
			}
			w.Line("errs.AddNested(\"\", \"\", v.Value.ValidateWith(errs.Options()))")
		case model.TypeList, model.TypeSet, model.TypeMap:
			if !g.hasGeneratedValidator(target) {
				g.diagnosticAt(validation.Danger, member.Source,
					"Union member `%s` targets `%s`, which has no generated validator", member.ID, target.ID)
				break
			}
			if g.memberOverrides(member, target) {
				if err := g.emitConstraintChecks(w, target, c, valueExpr, quoted(""), quoted("")); err != nil {
					return err
				}
				w.Line("v.Value.validateContents(errs, \"\", \"\")")
			} else {
				w.Line("errs.AddNested(\"\", \"\", v.Value.ValidateWith(errs.Options()))")
			}
		default:
			if hasApplicable(c, target) {
				if err := g.emitConstraintChecks(w, target, c, valueExpr, quoted(""), quoted("")); err != nil {
					return err
				}
			}
			g.emitEnumMembership(w, target, valueExpr, quoted(""), quoted(""))
		}
		w.Line("return errs.Err()")
		w.Out()
		w.Line("}")
		w.Line("")
	}
	return nil
}

func (g *generator) registerPattern(pattern string, owner model.ShapeID, source idl.SourceLocation) (string, error) {
	if name, ok := g.patterns[pattern]; ok {
		return name, nil
	}
	if _, err := regexp.Compile(pattern); err != nil {
		g.diagnosticAt(validation.Danger, source,
			"@pattern %q on `%s` is not supported by Go's RE2 regular expressions: %v", pattern, owner, err)
		return "", fmt.Errorf("golang: invalid @pattern %q on `%s`: %w", pattern, owner, err)
	}
	name := fmt.Sprintf("pattern%d", len(g.patternOrder))
	g.patterns[pattern] = name
	g.patternOrder = append(g.patternOrder, pattern)
	return name, nil
}

// stringValueExpr converts named string types (including @enum string shapes)
// to string where a constraint helper requires the predeclared type.
func (g *generator) stringValueExpr(target *model.Shape, expr string) string {
	if target.Type == model.TypeString {
		if _, named := g.typeNames[target.ID]; named {
			return "string(" + expr + ")"
		}
	}
	return expr
}

func (g *generator) addSmithyImport(w *fileWriter) {
	w.AddImport(g.module+"/internal/smithy", "")
}
