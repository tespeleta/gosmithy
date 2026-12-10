// Package jmespath vendors the JMESPath lexer, parser, and AST.
// The source is github.com/jmespath-community/go-jmespath/pkg/parsing (Apache-2.0).
// gosmithy compiles a small subset at build time; it never interprets expressions.
package jmespath

import "fmt"

// NodeType is the kind of an AST node.
type NodeType = astNodeType

// AST node kinds.
// ParseStandard accepts only the standard kinds; the rest are exported for diagnostics.
const (
	NodeEmpty                = ASTEmpty
	NodeArithmeticExpression = ASTArithmeticExpression
	NodeArithmeticUnary      = ASTArithmeticUnaryExpression
	NodeComparator           = ASTComparator
	NodeCurrent              = ASTCurrentNode
	NodeRoot                 = ASTRootNode
	NodeExpRef               = ASTExpRef
	NodeFunction             = ASTFunctionExpression
	NodeField                = ASTField
	NodeFilterProjection     = ASTFilterProjection
	NodeFlatten              = ASTFlatten
	NodeIdentity             = ASTIdentity
	NodeIndex                = ASTIndex
	NodeIndexExpression      = ASTIndexExpression
	NodeKeyValPair           = ASTKeyValPair
	NodeLiteral              = ASTLiteral
	NodeMultiSelectHash      = ASTMultiSelectHash
	NodeMultiSelectList      = ASTMultiSelectList
	NodeOr                   = ASTOrExpression
	NodeAnd                  = ASTAndExpression
	NodeNot                  = ASTNotExpression
	NodePipe                 = ASTPipe
	NodeProjection           = ASTProjection
	NodeSubexpression        = ASTSubexpression
	NodeSlice                = ASTSlice
	NodeValueProjection      = ASTValueProjection
	NodeLet                  = ASTLetExpression
	NodeVariable             = ASTVariable
	NodeBindings             = ASTBindings
	NodeBinding              = ASTBinding
)

// KindName returns the name of the node's kind.
func (node ASTNode) KindName() string {
	return node.NodeType.String()
}

// standardFunctions are the functions defined by the JMESPath specification.
var standardFunctions = map[string]bool{
	"abs":         true,
	"avg":         true,
	"ceil":        true,
	"contains":    true,
	"ends_with":   true,
	"floor":       true,
	"join":        true,
	"keys":        true,
	"length":      true,
	"map":         true,
	"max":         true,
	"max_by":      true,
	"merge":       true,
	"min":         true,
	"min_by":      true,
	"not_null":    true,
	"reverse":     true,
	"sort":        true,
	"sort_by":     true,
	"starts_with": true,
	"sum":         true,
	"to_array":    true,
	"to_number":   true,
	"to_string":   true,
	"type":        true,
	"values":      true,
}

// ParseStandard parses expression and rejects syntax outside standard JMESPath.
func ParseStandard(expression string) (ASTNode, error) {
	ast, err := NewParser().Parse(expression)
	if err != nil {
		return ASTNode{}, err
	}
	if err := checkStandard(ast); err != nil {
		return ASTNode{}, err
	}
	return ast, nil
}

// checkStandard walks the tree and rejects community-only syntax.
func checkStandard(node ASTNode) error {
	switch node.NodeType {
	case ASTArithmeticExpression, ASTArithmeticUnaryExpression:
		return fmt.Errorf("arithmetic expressions are not standard JMESPath")
	case ASTRootNode:
		return fmt.Errorf("root expressions are not standard JMESPath")
	case ASTLetExpression, ASTBindings, ASTBinding, ASTVariable:
		return fmt.Errorf("let expressions are not standard JMESPath")
	case ASTFunctionExpression:
		name, _ := node.Value.(string)
		if !standardFunctions[name] {
			return fmt.Errorf("function %q is not a standard JMESPath function", name)
		}
	}
	for _, child := range node.Children {
		if err := checkStandard(child); err != nil {
			return err
		}
	}
	return nil
}
