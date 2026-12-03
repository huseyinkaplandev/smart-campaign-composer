// Package segment parses, validates and compiles the closed segment rule DSL
// (DECISIONS #5, #43).
//
// Rule JSON never reaches SQL. Parse turns it into typed values drawn from the
// whitelists below, and Compile builds SQL only from constant fragments in
// this package; every user value becomes a bound parameter.
package segment

import "slices"

// Rule is a validated segment rule. Only Parse produces a non-empty Rule.
type Rule struct {
	root *group
}

// ExcludesByEvent reports whether the rule has a not_occurred or an
// occurred_without_later condition at any depth.
func (r Rule) ExcludesByEvent() bool {
	return r.root != nil && excludesByEvent(r.root)
}

func excludesByEvent(n node) bool {
	switch n := n.(type) {
	case *group:
		return slices.ContainsFunc(n.children, excludesByEvent)
	case *eventCondition:
		return n.operator == operatorNotOccurred || n.operator == operatorOccurredWithoutLater
	}
	return false
}

type node interface {
	isNode()
}

type groupKind int

const (
	groupAll groupKind = iota + 1
	groupAny
)

type attribute int

const (
	attributeCity attribute = iota + 1
)

type eventType int

const (
	eventAddToCart eventType = iota + 1
	eventPurchase
)

type operator int

const (
	operatorEqual operator = iota + 1
	operatorNotEqual
	operatorIn
	operatorNotIn
	operatorOccurred
	operatorNotOccurred
	operatorOccurredWithoutLater
)

type group struct {
	kind     groupKind
	children []node
}

type attributeCondition struct {
	attribute attribute
	operator  operator
	values    []string
}

type eventCondition struct {
	event      eventType
	operator   operator
	laterEvent eventType
	withinDays int32
}

func (*group) isNode()              {}
func (*attributeCondition) isNode() {}
func (*eventCondition) isNode()     {}

// Whitelists: the only JSON strings that map to fields, events and operators.
// Consent fields (sms_opt_in, email_opt_in, phone, email) are deliberately
// absent; the backend adds consent filters itself (audience.go).
var (
	groupKeys = map[string]groupKind{
		"all": groupAll,
		"any": groupAny,
	}
	attributes = map[string]attribute{
		"city": attributeCity,
	}
	events = map[string]eventType{
		"add_to_cart": eventAddToCart,
		"purchase":    eventPurchase,
	}
	attributeOperators = map[string]operator{
		"eq":     operatorEqual,
		"neq":    operatorNotEqual,
		"in":     operatorIn,
		"not_in": operatorNotIn,
	}
	eventOperators = map[string]operator{
		"occurred":               operatorOccurred,
		"not_occurred":           operatorNotOccurred,
		"occurred_without_later": operatorOccurredWithoutLater,
	}
)

// takesSingleValue reports whether an attribute operator takes "value" rather
// than "values". Parse and OutputSchema both read it, so they cannot drift.
func (o operator) takesSingleValue() bool {
	return o == operatorEqual || o == operatorNotEqual
}

// takesLaterEvent reports whether an event operator needs "later_event".
func (o operator) takesLaterEvent() bool {
	return o == operatorOccurredWithoutLater
}

func (k groupKind) key() string {
	for name, kind := range groupKeys {
		if kind == k {
			return name
		}
	}
	return ""
}
