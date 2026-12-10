package golang

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/tespeleta/gosmithy/internal/thirdparty/jmespath"
	"github.com/tespeleta/gosmithy/model"
	"github.com/tespeleta/gosmithy/validation"
)

type conditionKind int

const (
	conditionNull conditionKind = iota
	conditionString
	conditionNumber
	conditionBool
	conditionTimestamp
	conditionEnum
	conditionIntEnum
	conditionList
	conditionSet
	conditionMap
	conditionStructure
)

func (k conditionKind) String() string {
	switch k {
	case conditionNull:
		return "null"
	case conditionString:
		return "string"
	case conditionNumber:
		return "number"
	case conditionBool:
		return "boolean"
	case conditionTimestamp:
		return "timestamp"
	case conditionEnum:
		return "enum"
	case conditionIntEnum:
		return "intEnum"
	case conditionList:
		return "list"
	case conditionSet:
		return "set"
	case conditionMap:
		return "map"
	case conditionStructure:
		return "structure"
	default:
		return "unknown"
	}
}

// conditionType is the static type of a compiled condition value.
type conditionType struct {
	kind  conditionKind
	shape *model.Shape
	elem  *conditionType
}

// conditionValue is a compiled JMESPath value.
// expr is a Go expression that is valid only when guard is true.
// A null literal has guard "false".
type conditionValue struct {
	typ    conditionType
	expr   string
	guard  string
	goType string

	literal  bool
	isInt    bool
	intValue int64
	number   float64
}

func (v conditionValue) present() string {
	if v.guard == "" {
		return "true"
	}
	return v.guard
}

// conditionCompiler compiles the supported JMESPath subset into Go expressions.
type conditionCompiler struct {
	g     *generator
	w     *fileWriter
	shape *model.Shape
}

// emitConditions emits ValidateConditions for reachable shapes with conditions.
// Unsupported shapes and expressions fail generation.
func (g *generator) emitConditions(w *fileWriter) error {
	seen := make(map[model.ShapeID]bool)
	for _, id := range g.closure {
		shape, ok := g.m.Shape(id)
		if !ok || seen[shape.ID] {
			continue
		}
		seen[shape.ID] = true
		conditions := shape.Conditions()
		if len(conditions) == 0 {
			continue
		}
		if err := g.emitShapeConditions(w, shape, conditions); err != nil {
			return err
		}
	}
	return nil
}

func (g *generator) emitShapeConditions(w *fileWriter, shape *model.Shape, conditions []model.Condition) error {
	if shape.IsMember() {
		return g.conditionFailure(shape, conditions[0], "conditions cannot be applied to members")
	}
	if !conditionShapeSupported(shape) {
		return g.conditionFailure(shape, conditions[0],
			fmt.Sprintf("conditions on %s shapes are not supported", shape.Type))
	}
	name, ok := g.typeName(shape)
	if !ok {
		return g.conditionFailure(shape, conditions[0], "the shape has no generated Go type")
	}
	root, err := g.conditionRoot(shape)
	if err != nil {
		return g.conditionFailure(shape, conditions[0], err.Error())
	}
	compiler := &conditionCompiler{g: g, w: w, shape: shape}
	g.addSmithyImport(w)
	w.Line("// ValidateConditions checks the smithy.contracts conditions of %s.", name)
	if shape.Type == model.TypeStructure {
		w.Line("func (v *%s) ValidateConditions() error {", name)
	} else {
		w.Line("func (v %s) ValidateConditions() error {", name)
	}
	w.In()
	if shape.Type == model.TypeStructure {
		w.Line("if v == nil {")
		w.In()
		w.Line("return nil")
		w.Out()
		w.Line("}")
	}
	w.Line("var errs smithy.ValidationErrors")
	for _, condition := range conditions {
		expression := condition.Expression
		if expression == "" {
			return g.conditionFailure(shape, condition, "the condition has no expression")
		}
		ast, err := jmespath.ParseStandard(expression)
		if err != nil {
			return g.conditionFailure(shape, condition, err.Error())
		}
		compiled, err := compiler.compile(root, ast)
		if err != nil {
			return g.conditionFailure(shape, condition, err.Error())
		}
		if compiled.typ.kind != conditionBool || compiled.guard != "" {
			return g.conditionFailure(shape, condition,
				fmt.Sprintf("expression must return a boolean, but returns %s", compiled.typ.kind))
		}
		w.Line("if !(%s) {", compiled.expr)
		w.In()
		w.Line("errs.Add(%s, %s, %s, %s, nil)", quoted(""), quoted(""), quoted("condition."+condition.Name), quoted(condition.Documentation))
		w.Out()
		w.Line("}")
	}
	w.Line("return errs.Err()")
	w.Out()
	w.Line("}")
	w.Line("")
	return nil
}

// conditionFailure records a generation failure naming the shape and condition.
func (g *generator) conditionFailure(shape *model.Shape, condition model.Condition, reason string) error {
	g.diagnosticAt(validation.Danger, shape.Source,
		"Condition `%s` on `%s` cannot be generated: %s (expression: %s)",
		condition.Name, shape.ID, reason, condition.Expression)
	return fmt.Errorf("golang: condition `%s` on `%s`: %s (expression: %s)", condition.Name, shape.ID, reason, condition.Expression)
}

// conditionShapeSupported reports whether a shape can carry ValidateConditions.
func conditionShapeSupported(shape *model.Shape) bool {
	switch shape.Type {
	case model.TypeStructure, model.TypeList, model.TypeSet, model.TypeMap,
		model.TypeEnum, model.TypeIntEnum:
		return true
	case model.TypeString:
		return shape.HasTrait(model.TraitEnum)
	default:
		return false
	}
}

// conditionRoot returns the compiled form of the shape's own value.
func (g *generator) conditionRoot(shape *model.Shape) (conditionValue, error) {
	name, ok := g.typeName(shape)
	if !ok {
		return conditionValue{}, fmt.Errorf("the shape has no generated Go type")
	}
	typ, err := g.conditionShapeType(shape, 0)
	if err != nil {
		return conditionValue{}, err
	}
	root := conditionValue{typ: typ, expr: "v", goType: name}
	switch shape.Type {
	case model.TypeList, model.TypeSet, model.TypeMap:
		root.guard = "v != nil"
	}
	return root, nil
}

// conditionShapeType maps a Smithy shape to its static condition type.
func (g *generator) conditionShapeType(shape *model.Shape, depth int) (conditionType, error) {
	if shape == nil {
		return conditionType{}, fmt.Errorf("the value has no target shape")
	}
	if depth > 16 {
		return conditionType{}, fmt.Errorf("the value type is nested too deeply")
	}
	switch shape.Type {
	case model.TypeStructure:
		return conditionType{kind: conditionStructure, shape: shape}, nil
	case model.TypeList, model.TypeSet:
		member, ok := shape.GetMember("member")
		if !ok {
			return conditionType{}, fmt.Errorf("list `%s` has no member", shape.ID)
		}
		target, ok := g.m.Shape(member.Target)
		if !ok {
			return conditionType{}, fmt.Errorf("member `%s` has no target shape", member.ID)
		}
		elem, err := g.conditionShapeType(target, depth+1)
		if err != nil {
			return conditionType{}, err
		}
		kind := conditionList
		if shape.Type == model.TypeSet {
			kind = conditionSet
		}
		return conditionType{kind: kind, shape: shape, elem: &elem}, nil
	case model.TypeMap:
		key, ok := shape.GetMember("key")
		if !ok {
			return conditionType{}, fmt.Errorf("map `%s` has no key member", shape.ID)
		}
		keyTarget, ok := g.m.Shape(key.Target)
		if !ok || keyTarget.Type != model.TypeString {
			return conditionType{}, fmt.Errorf("map `%s` does not have string keys", shape.ID)
		}
		value, ok := shape.GetMember("value")
		if !ok {
			return conditionType{}, fmt.Errorf("map `%s` has no value member", shape.ID)
		}
		valueTarget, ok := g.m.Shape(value.Target)
		if !ok {
			return conditionType{}, fmt.Errorf("member `%s` has no target shape", value.ID)
		}
		elem, err := g.conditionShapeType(valueTarget, depth+1)
		if err != nil {
			return conditionType{}, err
		}
		return conditionType{kind: conditionMap, shape: shape, elem: &elem}, nil
	case model.TypeEnum:
		return conditionType{kind: conditionEnum, shape: shape}, nil
	case model.TypeIntEnum:
		return conditionType{kind: conditionIntEnum, shape: shape}, nil
	case model.TypeString:
		return conditionType{kind: conditionString, shape: shape}, nil
	case model.TypeBoolean:
		return conditionType{kind: conditionBool, shape: shape}, nil
	case model.TypeByte, model.TypeShort, model.TypeInteger, model.TypeLong,
		model.TypeFloat, model.TypeDouble:
		return conditionType{kind: conditionNumber, shape: shape}, nil
	case model.TypeTimestamp:
		return conditionType{kind: conditionTimestamp, shape: shape}, nil
	default:
		return conditionType{}, fmt.Errorf("%s values are not supported in conditions", shape.Type)
	}
}

// compile converts one AST node into a Go expression.
func (c *conditionCompiler) compile(root conditionValue, node jmespath.ASTNode) (conditionValue, error) {
	switch node.NodeType {
	case jmespath.NodeCurrent:
		return root, nil
	case jmespath.NodeField:
		name, ok := node.Value.(string)
		if !ok {
			return conditionValue{}, fmt.Errorf("invalid field node")
		}
		return c.access(root, name)
	case jmespath.NodeSubexpression:
		if len(node.Children) != 2 || node.Children[1].NodeType != jmespath.NodeField {
			return conditionValue{}, fmt.Errorf("unsupported subexpression syntax")
		}
		left, err := c.compile(root, node.Children[0])
		if err != nil {
			return conditionValue{}, err
		}
		name, ok := node.Children[1].Value.(string)
		if !ok {
			return conditionValue{}, fmt.Errorf("invalid field node")
		}
		return c.access(left, name)
	case jmespath.NodeLiteral:
		return c.literal(node.Value)
	case jmespath.NodeComparator:
		return c.comparison(root, node)
	case jmespath.NodeAnd, jmespath.NodeOr:
		return c.logical(root, node)
	case jmespath.NodeNot:
		return c.not(root, node)
	case jmespath.NodeFunction:
		return c.function(root, node)
	default:
		return conditionValue{}, fmt.Errorf("unsupported JMESPath syntax: %s", node.KindName())
	}
}

// access resolves a field access on a structure value.
func (c *conditionCompiler) access(base conditionValue, name string) (conditionValue, error) {
	if base.typ.kind != conditionStructure || base.typ.shape == nil {
		return conditionValue{}, fmt.Errorf("cannot access field %q on a %s value", name, base.typ.kind)
	}
	member, ok := base.typ.shape.GetMember(name)
	if !ok {
		return conditionValue{}, fmt.Errorf("field %q does not exist on %s", name, base.typ.shape.ID)
	}
	target, ok := c.g.m.Shape(member.Target)
	if !ok {
		return conditionValue{}, fmt.Errorf("field %q has no target shape", name)
	}
	typ, err := c.g.conditionShapeType(target, 0)
	if err != nil {
		return conditionValue{}, fmt.Errorf("field %q: %w", name, err)
	}
	field := base.expr + "." + c.g.fieldName(member)
	value := conditionValue{typ: typ, expr: field, goType: c.goType(target)}
	switch {
	case c.g.optionalFor(member, target):
		value.guard = field + ".HasValue()"
		value.expr = field + ".MustValue()"
	case c.g.fieldIsPlainValue(member, target):
	case target.Type == model.TypeStructure:
		value.guard = field + " != nil"
	case fieldHasPointerWrapper(target):
		value.guard = field + " != nil"
		value.expr = "*" + field
	default:
		value.guard = field + " != nil"
	}
	return value, nil
}

// goType returns the Go value type of a shape without registering imports.
func (c *conditionCompiler) goType(shape *model.Shape) string {
	if name, ok := c.g.typeName(shape); ok {
		return name
	}
	switch shape.Type {
	case model.TypeString:
		return "string"
	case model.TypeBlob:
		return "[]byte"
	case model.TypeBoolean:
		return "bool"
	case model.TypeByte:
		return "int8"
	case model.TypeShort:
		return "int16"
	case model.TypeInteger:
		return "int32"
	case model.TypeLong:
		return "int64"
	case model.TypeFloat:
		return "float32"
	case model.TypeDouble:
		return "float64"
	case model.TypeBigInteger:
		return "*big.Int"
	case model.TypeBigDecimal:
		return "Decimal"
	case model.TypeTimestamp:
		return "time.Time"
	default:
		return ""
	}
}

// methodReceiver parenthesizes a dereferenced value used as a method receiver.
func methodReceiver(expr string) string {
	if strings.HasPrefix(expr, "*") {
		return "(" + expr + ")"
	}
	return expr
}

// literal converts a literal AST value.
func (c *conditionCompiler) literal(value any) (conditionValue, error) {
	switch typed := value.(type) {
	case nil:
		return conditionValue{typ: conditionType{kind: conditionNull}, guard: "false"}, nil
	case string:
		return conditionValue{typ: conditionType{kind: conditionString}, expr: strconv.Quote(typed), literal: true}, nil
	case bool:
		return conditionValue{typ: conditionType{kind: conditionBool}, expr: strconv.FormatBool(typed), literal: true}, nil
	case float64:
		isInt := typed == float64(int64(typed))
		return conditionValue{
			typ:      conditionType{kind: conditionNumber},
			expr:     strconv.FormatFloat(typed, 'g', -1, 64),
			literal:  true,
			isInt:    isInt,
			intValue: int64(typed),
			number:   typed,
		}, nil
	default:
		return conditionValue{}, fmt.Errorf("unsupported literal value of type %T", value)
	}
}

// logical compiles && and ||.
func (c *conditionCompiler) logical(root conditionValue, node jmespath.ASTNode) (conditionValue, error) {
	left, err := c.compile(root, node.Children[0])
	if err != nil {
		return conditionValue{}, err
	}
	right, err := c.compile(root, node.Children[1])
	if err != nil {
		return conditionValue{}, err
	}
	if left.typ.kind != conditionBool || right.typ.kind != conditionBool {
		return conditionValue{}, fmt.Errorf("logical operators require boolean values")
	}
	operator := "&&"
	if node.NodeType == jmespath.NodeOr {
		operator = "||"
	}
	return conditionValue{
		typ:  conditionType{kind: conditionBool},
		expr: "(" + left.expr + " " + operator + " " + right.expr + ")",
	}, nil
}

// not compiles the ! operator.
func (c *conditionCompiler) not(root conditionValue, node jmespath.ASTNode) (conditionValue, error) {
	value, err := c.compile(root, node.Children[0])
	if err != nil {
		return conditionValue{}, err
	}
	if value.typ.kind != conditionBool {
		return conditionValue{}, fmt.Errorf("! requires a boolean value")
	}
	return conditionValue{
		typ:  conditionType{kind: conditionBool},
		expr: "!(" + value.expr + ")",
	}, nil
}

// comparison compiles a comparator node.
func (c *conditionCompiler) comparison(root conditionValue, node jmespath.ASTNode) (conditionValue, error) {
	left, err := c.compile(root, node.Children[0])
	if err != nil {
		return conditionValue{}, err
	}
	right, err := c.compile(root, node.Children[1])
	if err != nil {
		return conditionValue{}, err
	}
	op, ok := node.Value.(jmespath.TokType)
	if !ok {
		return conditionValue{}, fmt.Errorf("invalid comparator")
	}
	if left.typ.kind == conditionNull || right.typ.kind == conditionNull {
		if op != jmespath.TOKEQ && op != jmespath.TOKNE {
			return conditionValue{}, fmt.Errorf("cannot order a null value")
		}
		present := left.present()
		if left.typ.kind == conditionNull {
			present = right.present()
		}
		if op == jmespath.TOKEQ {
			return boolCondition("!(" + present + ")"), nil
		}
		return boolCondition(present), nil
	}
	equality, ordered, err := c.operandTypes(left, right)
	if err != nil {
		return conditionValue{}, err
	}
	if op == jmespath.TOKEQ || op == jmespath.TOKNE {
		expr, err := c.equalExpression(left, right, equality)
		if err != nil {
			return conditionValue{}, err
		}
		result := expr
		if left.present() != "true" || right.present() != "true" {
			leftPresent := "(" + left.present() + ")"
			rightPresent := "(" + right.present() + ")"
			result = "((!" + leftPresent + " && !" + rightPresent + ") || (" +
				leftPresent + " && " + rightPresent + " && " + expr + "))"
		}
		if op == jmespath.TOKNE {
			result = "!(" + result + ")"
		}
		return boolCondition(result), nil
	}
	if !ordered {
		return conditionValue{}, fmt.Errorf("cannot order %s values", left.typ.kind)
	}
	expr, err := c.orderExpression(left, right, op)
	if err != nil {
		return conditionValue{}, err
	}
	return boolCondition(andGuard(left.present(), right.present(), expr)), nil
}

// operandTypes checks that two operands may be compared.
func (c *conditionCompiler) operandTypes(left, right conditionValue) (equality, ordered bool, err error) {
	if left.typ.kind == right.typ.kind {
		switch left.typ.kind {
		case conditionString, conditionNumber, conditionBool, conditionTimestamp:
			return true, left.typ.kind != conditionBool, nil
		case conditionEnum:
			if left.typ.shape != right.typ.shape {
				return false, false, fmt.Errorf("cannot compare different enums")
			}
			return true, true, nil
		case conditionIntEnum:
			if left.typ.shape != right.typ.shape {
				return false, false, fmt.Errorf("cannot compare different intEnums")
			}
			return true, true, nil
		default:
			return false, false, fmt.Errorf("cannot compare %s values", left.typ.kind)
		}
	}
	switch {
	case left.typ.kind == conditionEnum && right.typ.kind == conditionString,
		left.typ.kind == conditionString && right.typ.kind == conditionEnum:
		return true, true, nil
	case left.typ.kind == conditionIntEnum && right.typ.kind == conditionNumber,
		left.typ.kind == conditionNumber && right.typ.kind == conditionIntEnum:
		return true, true, nil
	default:
		return false, false, fmt.Errorf("cannot compare %s and %s values", left.typ.kind, right.typ.kind)
	}
}

// equalExpression renders the equality of two compatible operands.
func (c *conditionCompiler) equalExpression(left, right conditionValue, equality bool) (string, error) {
	if !equality {
		return "", fmt.Errorf("values are not comparable for equality")
	}
	switch left.typ.kind {
	case conditionTimestamp:
		return methodReceiver(left.expr) + ".Equal(" + right.expr + ")", nil
	case conditionNumber:
		l, r, err := c.numericOperands(left, right)
		if err != nil {
			return "", err
		}
		return l + " == " + r, nil
	case conditionString:
		return c.stringExpr(left) + " == " + c.stringExpr(right), nil
	case conditionEnum:
		if right.typ.kind == conditionString {
			return c.stringExpr(left) + " == " + c.stringExpr(right), nil
		}
		return left.expr + " == " + right.expr, nil
	case conditionIntEnum:
		if right.typ.kind == conditionNumber {
			return c.intEnumNumber(left, right, "==")
		}
		return left.expr + " == " + right.expr, nil
	case conditionBool:
		return left.expr + " == " + right.expr, nil
	default:
		return "", fmt.Errorf("cannot compare %s values", left.typ.kind)
	}
}

// orderExpression renders an ordered comparison.
func (c *conditionCompiler) orderExpression(left, right conditionValue, op jmespath.TokType) (string, error) {
	if left.typ.kind == conditionTimestamp {
		receiver := methodReceiver(left.expr)
		switch op {
		case jmespath.TOKLT:
			return receiver + ".Before(" + right.expr + ")", nil
		case jmespath.TOKLTE:
			return "!" + receiver + ".After(" + right.expr + ")", nil
		case jmespath.TOKGT:
			return receiver + ".After(" + right.expr + ")", nil
		case jmespath.TOKGTE:
			return "!" + receiver + ".Before(" + right.expr + ")", nil
		default:
			return "", fmt.Errorf("invalid timestamp comparison")
		}
	}
	operator, err := comparisonOperator(op)
	if err != nil {
		return "", err
	}
	switch left.typ.kind {
	case conditionNumber:
		l, r, err := c.numericOperands(left, right)
		if err != nil {
			return "", err
		}
		return l + " " + operator + " " + r, nil
	case conditionString:
		return c.stringExpr(left) + " " + operator + " " + c.stringExpr(right), nil
	case conditionEnum:
		if right.typ.kind == conditionString {
			return c.stringExpr(left) + " " + operator + " " + c.stringExpr(right), nil
		}
		return left.expr + " " + operator + " " + right.expr, nil
	case conditionIntEnum:
		if right.typ.kind == conditionNumber {
			return c.intEnumNumber(left, right, operator)
		}
		return left.expr + " " + operator + " " + right.expr, nil
	default:
		return "", fmt.Errorf("cannot order %s values", left.typ.kind)
	}
}

// stringExpr converts a named string type to string for string helpers.
func (c *conditionCompiler) stringExpr(value conditionValue) string {
	if value.goType != "" && value.goType != "string" {
		return "string(" + value.expr + ")"
	}
	return value.expr
}

// intEnumNumber renders an intEnum comparison against a number.
func (c *conditionCompiler) intEnumNumber(left, right conditionValue, operator string) (string, error) {
	if right.literal {
		if right.isInt {
			return "int64(" + left.expr + ") " + operator + " " + strconv.FormatInt(right.intValue, 10), nil
		}
		return "float64(" + left.expr + ") " + operator + " " + strconv.FormatFloat(right.number, 'g', -1, 64), nil
	}
	if isIntegerGoType(right.goType) {
		return "int64(" + left.expr + ") " + operator + " int64(" + right.expr + ")", nil
	}
	return "float64(" + left.expr + ") " + operator + " " + right.expr, nil
}

// numericOperands renders both sides of a numeric comparison.
func (c *conditionCompiler) numericOperands(left, right conditionValue) (string, string, error) {
	if !left.literal && !right.literal {
		if left.goType == right.goType {
			return left.expr, right.expr, nil
		}
		if isIntegerGoType(left.goType) && isIntegerGoType(right.goType) {
			return "int64(" + left.expr + ")", "int64(" + right.expr + ")", nil
		}
		return "float64(" + left.expr + ")", "float64(" + right.expr + ")", nil
	}
	if left.literal && right.literal {
		return strconv.FormatFloat(left.number, 'g', -1, 64),
			strconv.FormatFloat(right.number, 'g', -1, 64), nil
	}
	literal, other := left, right
	if right.literal {
		literal, other = right, left
	}
	text, convertOther := numberLiteral(literal, other.goType)
	if convertOther {
		otherExpr := "float64(" + other.expr + ")"
		if left.literal {
			return text, otherExpr, nil
		}
		return otherExpr, text, nil
	}
	if left.literal {
		return text, other.expr, nil
	}
	return other.expr, text, nil
}

// numberLiteral renders literal for a comparison with otherType.
func numberLiteral(literal conditionValue, otherType string) (text string, convertOther bool) {
	if literal.isInt {
		return strconv.FormatInt(literal.intValue, 10), false
	}
	if isIntegerGoType(otherType) {
		return strconv.FormatFloat(literal.number, 'g', -1, 64), true
	}
	return strconv.FormatFloat(literal.number, 'g', -1, 64), false
}

func isIntegerGoType(name string) bool {
	switch name {
	case "int8", "int16", "int32", "int64", "int":
		return true
	default:
		return false
	}
}

func isFloatGoType(name string) bool {
	return name == "float32" || name == "float64"
}

func comparisonOperator(op jmespath.TokType) (string, error) {
	switch op {
	case jmespath.TOKLT:
		return "<", nil
	case jmespath.TOKLTE:
		return "<=", nil
	case jmespath.TOKGT:
		return ">", nil
	case jmespath.TOKGTE:
		return ">=", nil
	default:
		return "", fmt.Errorf("invalid comparison operator")
	}
}

// isStringKind reports whether a kind is string-backed.
func isStringKind(kind conditionKind) bool {
	return kind == conditionString || kind == conditionEnum
}

func boolCondition(expr string) conditionValue {
	return conditionValue{typ: conditionType{kind: conditionBool}, expr: expr}
}

// function compiles a whitelisted JMESPath function call.
func (c *conditionCompiler) function(root conditionValue, node jmespath.ASTNode) (conditionValue, error) {
	name, ok := node.Value.(string)
	if !ok {
		return conditionValue{}, fmt.Errorf("invalid function name")
	}
	args := make([]conditionValue, 0, len(node.Children))
	for _, child := range node.Children {
		arg, err := c.compile(root, child)
		if err != nil {
			return conditionValue{}, err
		}
		args = append(args, arg)
	}
	switch name {
	case "length":
		return c.length(args)
	case "contains":
		return c.contains(args)
	case "starts_with", "ends_with":
		return c.affix(name, args)
	default:
		return conditionValue{}, fmt.Errorf("function %q is not supported in conditions", name)
	}
}

func (c *conditionCompiler) length(args []conditionValue) (conditionValue, error) {
	if len(args) != 1 {
		return conditionValue{}, fmt.Errorf("length requires one argument")
	}
	arg := args[0]
	switch arg.typ.kind {
	case conditionString, conditionEnum:
		c.w.AddImport("unicode/utf8", "")
		return conditionValue{typ: conditionType{kind: conditionNumber}, expr: "utf8.RuneCountInString(" + c.stringExpr(arg) + ")", guard: arg.guard, goType: "int"}, nil
	case conditionList, conditionSet, conditionMap:
		return conditionValue{typ: conditionType{kind: conditionNumber}, expr: "len(" + arg.expr + ")", guard: arg.guard, goType: "int"}, nil
	default:
		return conditionValue{}, fmt.Errorf("length is not supported on %s values", arg.typ.kind)
	}
}

func (c *conditionCompiler) contains(args []conditionValue) (conditionValue, error) {
	if len(args) != 2 {
		return conditionValue{}, fmt.Errorf("contains requires two arguments")
	}
	haystack, needle := args[0], args[1]
	guard := andGuard(haystack.present(), needle.present())
	switch haystack.typ.kind {
	case conditionString, conditionEnum:
		if !isStringKind(needle.typ.kind) {
			return conditionValue{}, fmt.Errorf("contains on a string requires a string needle")
		}
		c.w.AddImport("strings", "")
		return boolCondition(andGuard(guard, "strings.Contains("+c.stringExpr(haystack)+", "+c.stringExpr(needle)+")")), nil
	case conditionList, conditionSet:
		if haystack.typ.elem == nil {
			return conditionValue{}, fmt.Errorf("contains needs a list element type")
		}
		if haystack.typ.shape.IsSparse() {
			return conditionValue{}, fmt.Errorf("contains is not supported on sparse lists")
		}
		if err := c.containsElem(*haystack.typ.elem, needle); err != nil {
			return conditionValue{}, err
		}
		c.w.AddImport("slices", "")
		return boolCondition(andGuard(guard, "slices.Contains("+haystack.expr+", "+needle.expr+")")), nil
	case conditionMap:
		if needle.typ.kind != conditionString {
			return conditionValue{}, fmt.Errorf("contains on a map requires a string key")
		}
		c.g.needsMapContains = true
		return boolCondition(andGuard(guard, "conditionMapContains("+haystack.expr+", "+needle.expr+")")), nil
	default:
		return conditionValue{}, fmt.Errorf("contains is not supported on %s values", haystack.typ.kind)
	}
}

// containsElem checks that needle can be used with slices.Contains for elem.
func (c *conditionCompiler) containsElem(elem conditionType, needle conditionValue) error {
	elemType := c.goType(elem.shape)
	switch elem.kind {
	case conditionString:
		if needle.typ.kind == conditionString {
			return nil
		}
	case conditionEnum:
		if needle.typ.kind == conditionString && needle.literal {
			return nil
		}
		if needle.typ.kind == conditionEnum && needle.typ.shape == elem.shape {
			return nil
		}
	case conditionIntEnum:
		if needle.typ.kind == conditionNumber && needle.literal && needle.isInt {
			return nil
		}
		if needle.typ.kind == conditionIntEnum && needle.typ.shape == elem.shape {
			return nil
		}
	case conditionNumber:
		if needle.typ.kind == conditionNumber && needle.literal {
			if needle.isInt && isIntegerGoType(elemType) {
				return nil
			}
			if isFloatGoType(elemType) {
				return nil
			}
		}
		if needle.typ.kind == conditionNumber && elemType == needle.goType {
			return nil
		}
	case conditionBool:
		if needle.typ.kind == conditionBool && needle.literal {
			return nil
		}
	}
	return fmt.Errorf("contains needle type %s is not compatible with %s elements", needle.typ.kind, elem.kind)
}

func (c *conditionCompiler) affix(name string, args []conditionValue) (conditionValue, error) {
	if len(args) != 2 {
		return conditionValue{}, fmt.Errorf("%s requires two arguments", name)
	}
	if !isStringKind(args[0].typ.kind) || !isStringKind(args[1].typ.kind) {
		return conditionValue{}, fmt.Errorf("%s requires string arguments", name)
	}
	method := "HasPrefix"
	if name == "ends_with" {
		method = "HasSuffix"
	}
	c.w.AddImport("strings", "")
	guard := andGuard(args[0].present(), args[1].present())
	return boolCondition(andGuard(guard, "strings."+method+"("+c.stringExpr(args[0])+", "+c.stringExpr(args[1])+")")), nil
}

func andGuard(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" && part != "true" {
			kept = append(kept, "("+part+")")
		}
	}
	if len(kept) == 0 {
		return "true"
	}
	return strings.Join(kept, " && ")
}
