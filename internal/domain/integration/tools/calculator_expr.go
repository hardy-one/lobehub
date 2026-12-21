package tools

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// The calculator uses a hand-written recursive-descent parser and evaluator.
// It never calls eval, shells out, or executes arbitrary code: only literals,
// arithmetic operators, parentheses, whitelisted math functions and whitelisted
// constants/variables can be evaluated.

type exprNode struct {
	kind  string // num, var, unary, binary, call
	num   float64
	name  string
	op    string
	left  *exprNode
	right *exprNode
	args  []*exprNode
}

func numberNode(value float64) *exprNode {
	return &exprNode{kind: "num", num: value}
}

func (n *exprNode) eval(vars map[string]float64) (float64, error) {
	switch n.kind {
	case "num":
		return n.num, nil
	case "var":
		switch n.name {
		case "pi":
			return math.Pi, nil
		case "e":
			return math.E, nil
		case "tau":
			return 2 * math.Pi, nil
		}
		value, ok := vars[n.name]
		if !ok {
			return 0, fmt.Errorf("unknown symbol %q", n.name)
		}
		return value, nil
	case "unary":
		value, err := n.left.eval(vars)
		if err != nil {
			return 0, err
		}
		if n.op == "-" {
			return -value, nil
		}
		return value, nil
	case "binary":
		left, err := n.left.eval(vars)
		if err != nil {
			return 0, err
		}
		right, err := n.right.eval(vars)
		if err != nil {
			return 0, err
		}
		switch n.op {
		case "+":
			return left + right, nil
		case "-":
			return left - right, nil
		case "*":
			return left * right, nil
		case "/":
			if right == 0 {
				return 0, fmt.Errorf("division by zero")
			}
			return left / right, nil
		case "%":
			if right == 0 {
				return 0, fmt.Errorf("division by zero")
			}
			return math.Mod(left, right), nil
		case "^":
			return math.Pow(left, right), nil
		default:
			return 0, fmt.Errorf("unsupported operator %q", n.op)
		}
	case "call":
		args := make([]float64, len(n.args))
		for i, arg := range n.args {
			value, err := arg.eval(vars)
			if err != nil {
				return 0, err
			}
			args[i] = value
		}
		return evalCall(n.name, args)
	default:
		return 0, fmt.Errorf("unsupported expression")
	}
}

func evalCall(name string, args []float64) (float64, error) {
	requireOne := func() (float64, error) {
		if len(args) != 1 {
			return 0, fmt.Errorf("%s expects 1 argument", name)
		}
		return args[0], nil
	}
	switch name {
	case "sqrt":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		if v < 0 {
			return 0, fmt.Errorf("sqrt of negative number")
		}
		return math.Sqrt(v), nil
	case "abs":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Abs(v), nil
	case "sin":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Sin(v), nil
	case "cos":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Cos(v), nil
	case "tan":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Tan(v), nil
	case "asin":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Asin(v), nil
	case "acos":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Acos(v), nil
	case "atan":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Atan(v), nil
	case "exp":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Exp(v), nil
	case "ln":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		if v <= 0 {
			return 0, fmt.Errorf("log of non-positive number")
		}
		return math.Log(v), nil
	case "log":
		if len(args) < 1 || len(args) > 2 {
			return 0, fmt.Errorf("log expects 1 or 2 arguments")
		}
		v := args[0]
		if v <= 0 {
			return 0, fmt.Errorf("log of non-positive number")
		}
		if len(args) == 2 {
			if args[1] <= 0 || args[1] == 1 {
				return 0, fmt.Errorf("invalid log base")
			}
			return math.Log(v) / math.Log(args[1]), nil
		}
		return math.Log(v), nil
	case "floor":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Floor(v), nil
	case "ceil":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Ceil(v), nil
	case "round":
		v, err := requireOne()
		if err != nil {
			return 0, err
		}
		return math.Round(v), nil
	case "min":
		if len(args) == 0 {
			return 0, fmt.Errorf("min expects at least 1 argument")
		}
		result := args[0]
		for _, arg := range args[1:] {
			if arg < result {
				result = arg
			}
		}
		return result, nil
	case "max":
		if len(args) == 0 {
			return 0, fmt.Errorf("max expects at least 1 argument")
		}
		result := args[0]
		for _, arg := range args[1:] {
			if arg > result {
				result = arg
			}
		}
		return result, nil
	case "pow":
		if len(args) != 2 {
			return 0, fmt.Errorf("pow expects 2 arguments")
		}
		return math.Pow(args[0], args[1]), nil
	default:
		return 0, fmt.Errorf("unsupported function %q", name)
	}
}

type calcParser struct {
	input string
	pos   int
}

func parseExpression(input string) (*exprNode, error) {
	if strings.TrimSpace(input) == "" {
		return nil, fmt.Errorf("expression is required")
	}
	if len(input) > 2048 {
		return nil, fmt.Errorf("expression is too long")
	}
	parser := &calcParser{input: input}
	node, err := parser.parseExpr()
	if err != nil {
		return nil, err
	}
	parser.skipSpace()
	if parser.pos != len(parser.input) {
		return nil, fmt.Errorf("unexpected token at position %d", parser.pos)
	}
	return node, nil
}

func (p *calcParser) skipSpace() {
	for p.pos < len(p.input) && unicode.IsSpace(rune(p.input[p.pos])) {
		p.pos++
	}
}

func (p *calcParser) peek() byte {
	p.skipSpace()
	if p.pos >= len(p.input) {
		return 0
	}
	return p.input[p.pos]
}

func (p *calcParser) parseExpr() (*exprNode, error) {
	left, err := p.parseTerm()
	if err != nil {
		return nil, err
	}
	for {
		op := p.peek()
		if op != '+' && op != '-' {
			return left, nil
		}
		p.pos++
		right, err := p.parseTerm()
		if err != nil {
			return nil, err
		}
		left = &exprNode{kind: "binary", op: string(op), left: left, right: right}
	}
}

func (p *calcParser) parseTerm() (*exprNode, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		op := p.peek()
		if op != '*' && op != '/' && op != '%' {
			return left, nil
		}
		p.pos++
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &exprNode{kind: "binary", op: string(op), left: left, right: right}
	}
}

func (p *calcParser) parseUnary() (*exprNode, error) {
	op := p.peek()
	if op == '+' || op == '-' {
		p.pos++
		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		if op == '+' {
			return operand, nil
		}
		return &exprNode{kind: "unary", op: "-", left: operand}, nil
	}
	return p.parsePower()
}

func (p *calcParser) parsePower() (*exprNode, error) {
	base, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	if p.peek() == '^' {
		p.pos++
		exponent, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &exprNode{kind: "binary", op: "^", left: base, right: exponent}, nil
	}
	return base, nil
}

func (p *calcParser) parsePrimary() (*exprNode, error) {
	ch := p.peek()
	switch {
	case ch == 0:
		return nil, fmt.Errorf("unexpected end of expression")
	case ch == '(':
		p.pos++
		node, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if p.peek() != ')' {
			return nil, fmt.Errorf("missing closing parenthesis")
		}
		p.pos++
		return node, nil
	case ch >= '0' && ch <= '9' || ch == '.':
		return p.parseNumber()
	case isIdentStart(ch):
		return p.parseIdentifier()
	default:
		return nil, fmt.Errorf("unexpected character %q", ch)
	}
}

func (p *calcParser) parseNumber() (*exprNode, error) {
	start := p.pos
	seenDot := false
	for p.pos < len(p.input) {
		ch := p.input[p.pos]
		if ch >= '0' && ch <= '9' {
			p.pos++
			continue
		}
		if ch == '.' && !seenDot {
			seenDot = true
			p.pos++
			continue
		}
		if ch == 'e' || ch == 'E' {
			next := p.pos + 1
			if next < len(p.input) && (p.input[next] == '+' || p.input[next] == '-') {
				next++
			}
			if next < len(p.input) && p.input[next] >= '0' && p.input[next] <= '9' {
				p.pos = next + 1
				for p.pos < len(p.input) && p.input[p.pos] >= '0' && p.input[p.pos] <= '9' {
					p.pos++
				}
				break
			}
		}
		break
	}
	raw := p.input[start:p.pos]
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, fmt.Errorf("invalid number %q", raw)
	}
	return numberNode(value), nil
}

func (p *calcParser) parseIdentifier() (*exprNode, error) {
	start := p.pos
	for p.pos < len(p.input) && isIdentPart(p.input[p.pos]) {
		p.pos++
	}
	name := p.input[start:p.pos]
	if p.peek() == '(' {
		p.pos++
		var args []*exprNode
		if p.peek() != ')' {
			for {
				arg, err := p.parseExpr()
				if err != nil {
					return nil, err
				}
				args = append(args, arg)
				if p.peek() == ',' {
					p.pos++
					continue
				}
				break
			}
		}
		if p.peek() != ')' {
			return nil, fmt.Errorf("missing closing parenthesis in call to %s", name)
		}
		p.pos++
		return &exprNode{kind: "call", name: name, args: args}, nil
	}
	return &exprNode{kind: "var", name: name}, nil
}

func isIdentStart(ch byte) bool {
	return ch == '_' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func isIdentPart(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9')
}

// Render turns the AST back into a simplified expression string.

func (n *exprNode) precedence() int {
	switch n.kind {
	case "num", "var":
		return 5
	case "call":
		return 4
	case "unary":
		return 3
	case "binary":
		switch n.op {
		case "^":
			return 4
		case "*", "/", "%":
			return 2
		default:
			return 1
		}
	default:
		return 0
	}
}

func (n *exprNode) String() string {
	if n == nil {
		return ""
	}
	switch n.kind {
	case "num":
		return formatCalcNumber(n.num)
	case "var":
		return n.name
	case "unary":
		return n.op + n.left.wrap(n.precedence())
	case "call":
		parts := make([]string, len(n.args))
		for i, arg := range n.args {
			parts[i] = arg.String()
		}
		return n.name + "(" + strings.Join(parts, ", ") + ")"
	case "binary":
		left := n.left.wrap(n.precedence())
		if n.op == "^" || n.op == "*" || n.op == "/" || n.op == "%" {
			right := n.right.wrap(n.precedence() + 1)
			return left + n.op + right
		}
		right := n.right.wrap(n.precedence() + 1)
		return left + " " + n.op + " " + right
	default:
		return ""
	}
}

func (n *exprNode) wrap(parentPrecedence int) string {
	if n == nil {
		return ""
	}
	if n.precedence() < parentPrecedence {
		return "(" + n.String() + ")"
	}
	return n.String()
}

func formatCalcNumber(value float64) string {
	if value == 0 {
		return "0"
	}
	if math.Trunc(value) == value && math.Abs(value) < 1e15 {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	return strconv.FormatFloat(value, 'g', 12, 64)
}

// differentiate returns the symbolic derivative of node with respect to
// variable, simplified for common polynomial and trigonometric cases.
func differentiate(n *exprNode, variable string) (*exprNode, error) {
	if n == nil {
		return numberNode(0), nil
	}
	switch n.kind {
	case "num":
		return numberNode(0), nil
	case "var":
		if n.name == variable {
			return numberNode(1), nil
		}
		return numberNode(0), nil
	case "unary":
		derived, err := differentiate(n.left, variable)
		if err != nil {
			return nil, err
		}
		return simplify(&exprNode{kind: "unary", op: n.op, left: derived}), nil
	case "binary":
		return differentiateBinary(n, variable)
	case "call":
		return differentiateCall(n, variable)
	default:
		return nil, fmt.Errorf("unsupported expression")
	}
}

func differentiateBinary(n *exprNode, variable string) (*exprNode, error) {
	left, err := differentiate(n.left, variable)
	if err != nil {
		return nil, err
	}
	right, err := differentiate(n.right, variable)
	if err != nil {
		return nil, err
	}
	switch n.op {
	case "+", "-":
		return simplify(&exprNode{kind: "binary", op: n.op, left: left, right: right}), nil
	case "*":
		// left' * right + left * right'
		first := &exprNode{kind: "binary", op: "*", left: left, right: n.right}
		second := &exprNode{kind: "binary", op: "*", left: n.left, right: right}
		return simplify(&exprNode{kind: "binary", op: "+", left: first, right: second}), nil
	case "/":
		// (left' * right - left * right') / right^2
		numeratorLeft := &exprNode{kind: "binary", op: "*", left: left, right: n.right}
		numeratorRight := &exprNode{kind: "binary", op: "*", left: n.left, right: right}
		numerator := &exprNode{kind: "binary", op: "-", left: numeratorLeft, right: numeratorRight}
		denominator := &exprNode{kind: "binary", op: "^", left: n.right, right: numberNode(2)}
		return simplify(&exprNode{kind: "binary", op: "/", left: numerator, right: denominator}), nil
	case "^":
		if !dependsOn(n.right, variable) {
			// exponent * base^(exponent-1) * base'
			coefficient := simplify(&exprNode{kind: "binary", op: "*", left: n.right,
				right: &exprNode{kind: "binary", op: "^", left: n.left,
					right: simplify(&exprNode{kind: "binary", op: "-", left: n.right, right: numberNode(1)})}})
			return simplify(&exprNode{kind: "binary", op: "*", left: coefficient, right: left}), nil
		}
		if !dependsOn(n.left, variable) {
			// base^exponent * ln(base) * exponent'
			factor := simplify(&exprNode{kind: "binary", op: "*",
				left:  n,
				right: &exprNode{kind: "call", name: "ln", args: []*exprNode{n.left}}})
			return simplify(&exprNode{kind: "binary", op: "*", left: factor, right: right}), nil
		}
		return nil, fmt.Errorf("unsupported derivative of variable exponent")
	default:
		return nil, fmt.Errorf("unsupported operator %q", n.op)
	}
}

func differentiateCall(n *exprNode, variable string) (*exprNode, error) {
	if len(n.args) != 1 {
		return nil, fmt.Errorf("unsupported derivative of %s with %d arguments", n.name, len(n.args))
	}
	u := n.args[0]
	uPrime, err := differentiate(u, variable)
	if err != nil {
		return nil, err
	}
	timesU := func(inner *exprNode) *exprNode {
		return &exprNode{kind: "binary", op: "*", left: inner, right: uPrime}
	}
	switch n.name {
	case "sin":
		return simplify(timesU(&exprNode{kind: "call", name: "cos", args: []*exprNode{u}})), nil
	case "cos":
		negativeSin := &exprNode{kind: "unary", op: "-",
			left: &exprNode{kind: "call", name: "sin", args: []*exprNode{u}}}
		return simplify(timesU(negativeSin)), nil
	case "tan":
		cos := &exprNode{kind: "call", name: "cos", args: []*exprNode{u}}
		denominator := &exprNode{kind: "binary", op: "^", left: cos, right: numberNode(2)}
		return simplify(&exprNode{kind: "binary", op: "/", left: uPrime, right: denominator}), nil
	case "exp":
		return simplify(timesU(&exprNode{kind: "call", name: "exp", args: []*exprNode{u}})), nil
	case "ln", "log":
		return simplify(&exprNode{kind: "binary", op: "/", left: uPrime, right: u}), nil
	case "sqrt":
		denominator := &exprNode{kind: "binary", op: "*", left: numberNode(2),
			right: &exprNode{kind: "call", name: "sqrt", args: []*exprNode{u}}}
		return simplify(&exprNode{kind: "binary", op: "/", left: uPrime, right: denominator}), nil
	default:
		return nil, fmt.Errorf("unsupported derivative of %s", n.name)
	}
}

func dependsOn(n *exprNode, variable string) bool {
	if n == nil {
		return false
	}
	switch n.kind {
	case "var":
		return n.name == variable
	case "unary":
		return dependsOn(n.left, variable)
	case "binary":
		return dependsOn(n.left, variable) || dependsOn(n.right, variable)
	case "call":
		for _, arg := range n.args {
			if dependsOn(arg, variable) {
				return true
			}
		}
	}
	return false
}

func simplify(n *exprNode) *exprNode {
	if n == nil {
		return numberNode(0)
	}
	switch n.kind {
	case "unary":
		operand := simplify(n.left)
		if operand.kind == "num" {
			return numberNode(-operand.num)
		}
		return &exprNode{kind: "unary", op: n.op, left: operand}
	case "call":
		args := make([]*exprNode, len(n.args))
		allConst := true
		for i, arg := range n.args {
			args[i] = simplify(arg)
			if args[i].kind != "num" {
				allConst = false
			}
		}
		node := &exprNode{kind: "call", name: n.name, args: args}
		if allConst {
			values := make([]float64, len(args))
			for i, arg := range args {
				values[i] = arg.num
			}
			if value, err := evalCall(n.name, values); err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) {
				return numberNode(value)
			}
		}
		return node
	case "binary":
		left := simplify(n.left)
		right := simplify(n.right)
		if left.kind == "num" && right.kind == "num" {
			value, err := (&exprNode{kind: "binary", op: n.op, left: left, right: right}).eval(nil)
			if err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) {
				return numberNode(value)
			}
		}
		switch n.op {
		case "+":
			if isZero(left) {
				return right
			}
			if isZero(right) {
				return left
			}
		case "-":
			if isZero(right) {
				return left
			}
			if isZero(left) {
				return simplify(&exprNode{kind: "unary", op: "-", left: right})
			}
		case "*":
			if isZero(left) || isZero(right) {
				return numberNode(0)
			}
			if isOne(left) {
				return right
			}
			if isOne(right) {
				return left
			}
			if left.kind != "num" && right.kind == "num" {
				left, right = right, left
			}
		case "/":
			if isZero(left) {
				return numberNode(0)
			}
			if isOne(right) {
				return left
			}
		case "^":
			if isZero(right) {
				return numberNode(1)
			}
			if isOne(right) {
				return left
			}
		}
		return &exprNode{kind: "binary", op: n.op, left: left, right: right}
	default:
		return n
	}
}

func isZero(n *exprNode) bool {
	return n != nil && n.kind == "num" && n.num == 0
}

func isOne(n *exprNode) bool {
	return n != nil && n.kind == "num" && n.num == 1
}
