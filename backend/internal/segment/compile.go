package segment

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrInvalidRule is returned for a Rule that did not come from Parse.
var ErrInvalidRule = errors.New("segment: rule was not produced by Parse")

// Predicate is a WHERE condition over users aliased as u. SQL holds only
// constant fragments from this file and $n placeholders; Args holds every value.
type Predicate struct {
	SQL  string
	Args []any
}

// Compile turns a validated rule into a parameterized predicate.
func Compile(rule Rule) (Predicate, error) {
	if rule.root == nil {
		return Predicate{}, ErrInvalidRule
	}
	compiler := &compiler{}
	if err := compiler.group(rule.root); err != nil {
		return Predicate{}, err
	}
	return Predicate{SQL: compiler.sql.String(), Args: compiler.args}, nil
}

type compiler struct {
	sql     strings.Builder
	args    []any
	aliases int
}

func (c *compiler) bind(value any) string {
	c.args = append(c.args, value)
	return "$" + strconv.Itoa(len(c.args))
}

func (c *compiler) alias() string {
	c.aliases++
	return "e" + strconv.Itoa(c.aliases)
}

func (c *compiler) node(current node) error {
	switch typed := current.(type) {
	case *group:
		return c.group(typed)
	case *attributeCondition:
		return c.attribute(typed)
	case *eventCondition:
		return c.event(typed)
	default:
		return fmt.Errorf("%w: unknown node %T", ErrInvalidRule, current)
	}
}

func (c *compiler) group(current *group) error {
	var joiner string
	switch current.kind {
	case groupAll:
		joiner = " AND "
	case groupAny:
		joiner = " OR "
	default:
		return fmt.Errorf("%w: unknown group kind %d", ErrInvalidRule, current.kind)
	}
	if len(current.children) == 0 {
		return fmt.Errorf("%w: empty group", ErrInvalidRule)
	}

	c.sql.WriteString("(")
	for index, child := range current.children {
		if index > 0 {
			c.sql.WriteString(joiner)
		}
		if err := c.node(child); err != nil {
			return err
		}
	}
	c.sql.WriteString(")")
	return nil
}

func (c *compiler) attribute(condition *attributeCondition) error {
	var column string
	switch condition.attribute {
	case attributeCity:
		column = "u.city"
	default:
		return fmt.Errorf("%w: unknown attribute %d", ErrInvalidRule, condition.attribute)
	}
	if len(condition.values) == 0 {
		return fmt.Errorf("%w: attribute condition without values", ErrInvalidRule)
	}

	switch condition.operator {
	case operatorEqual:
		c.sql.WriteString(column + " = " + c.bind(condition.values[0]))
	case operatorNotEqual:
		c.sql.WriteString(column + " <> " + c.bind(condition.values[0]))
	case operatorIn:
		c.sql.WriteString(column + " = ANY(" + c.bind(condition.values) + ")")
	case operatorNotIn:
		c.sql.WriteString(column + " <> ALL(" + c.bind(condition.values) + ")")
	default:
		return fmt.Errorf("%w: unknown attribute operator %d", ErrInvalidRule, condition.operator)
	}
	return nil
}

func (c *compiler) event(condition *eventCondition) error {
	eventName, err := eventValue(condition.event)
	if err != nil {
		return err
	}

	var prefix string
	switch condition.operator {
	case operatorOccurred, operatorOccurredWithoutLater:
		prefix = "EXISTS"
	case operatorNotOccurred:
		prefix = "NOT EXISTS"
	default:
		return fmt.Errorf("%w: unknown event operator %d", ErrInvalidRule, condition.operator)
	}

	alias := c.alias()
	c.sql.WriteString(prefix + " (SELECT 1 FROM user_events " + alias +
		" WHERE " + alias + ".user_id = u.id" +
		" AND " + alias + ".type = " + c.bind(eventName) +
		" AND " + alias + ".occurred_at >= now() - make_interval(days => " + c.bind(condition.withinDays) + ")")

	if condition.operator == operatorOccurredWithoutLater {
		laterName, err := eventValue(condition.laterEvent)
		if err != nil {
			return err
		}
		later := c.alias()
		c.sql.WriteString(" AND NOT EXISTS (SELECT 1 FROM user_events " + later +
			" WHERE " + later + ".user_id = u.id" +
			" AND " + later + ".type = " + c.bind(laterName) +
			" AND " + later + ".occurred_at > " + alias + ".occurred_at)")
	}
	c.sql.WriteString(")")
	return nil
}

// eventValue maps an event to the user_events.type value. The value comes
// from this constant table, never from the rule JSON.
func eventValue(event eventType) (string, error) {
	switch event {
	case eventAddToCart:
		return "add_to_cart", nil
	case eventPurchase:
		return "purchase", nil
	default:
		return "", fmt.Errorf("%w: unknown event %d", ErrInvalidRule, event)
	}
}
