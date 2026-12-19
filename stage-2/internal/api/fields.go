package api

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"exposure/internal/version"
)

var (
	packageName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	identifier  = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
	integerForm = regexp.MustCompile(`^-?[0-9]+$`)
)

// maxDay leaves room to add the longest fix-by period without overflow.
const maxDay = math.MaxInt64 - 1000

// check collects the first thing wrong with a body, so that reading the body
// can be written without an error test after every field.
type check struct{ problem *apiError }

func (c *check) fail(message string) {
	if c.problem == nil {
		c.problem = invalid(message)
	}
}

// object is a JSON object being validated.
type object struct {
	check   *check
	members map[string]any
}

// object requires value to be an object with no member other than names.
func (c *check) object(value any, names ...string) object {
	members, ok := value.(map[string]any)
	if !ok {
		c.fail("a JSON object is required")
		return object{check: c}
	}
	for name := range members {
		if !slices.Contains(names, name) {
			c.fail("unknown field " + strconv.Quote(name))
		}
	}
	return object{check: c, members: members}
}

func (o object) has(name string) bool {
	_, ok := o.members[name]
	return ok
}

func (o object) value(name string) any {
	value, ok := o.members[name]
	if !ok {
		o.check.fail("missing field " + name)
	}
	return value
}

// text requires a non-empty string.
func (o object) text(name string) string {
	text, ok := o.value(name).(string)
	if !ok || text == "" {
		o.check.fail(name + " must be a non-empty string")
	}
	return text
}

func (o object) matching(name string, form *regexp.Regexp) string {
	text := o.text(name)
	if !form.MatchString(text) {
		o.check.fail(name + " is not well formed")
	}
	return text
}

func (o object) integer(name string, low, high int64) int64 {
	return o.check.integer(o.value(name), name, low, high)
}

func (c *check) integer(value any, name string, low, high int64) int64 {
	number, ok := value.(json.Number)
	if ok && integerForm.MatchString(number.String()) {
		n, err := strconv.ParseInt(number.String(), 10, 64)
		if err == nil && n >= low && n <= high {
			return n
		}
	}
	c.fail(name + " must be an integer from " + strconv.FormatInt(low, 10) + " to " + strconv.FormatInt(high, 10))
	return low
}

func (o object) day() int64 { return o.integer("day", 0, maxDay) }

func (o object) list(name string) []any {
	list, ok := o.value(name).([]any)
	if !ok {
		o.check.fail(name + " must be a list")
	}
	return list
}

// pkg reads the package an object names. Without an ecosystem it is plain.
func (o object) pkg() version.Package {
	p := version.Package{Ecosystem: version.Plain, Name: o.matching("package", packageName)}
	if o.has("ecosystem") {
		text, _ := o.value("ecosystem").(string)
		ecosystem, err := version.ParseEcosystem(text)
		if err != nil {
			o.check.fail("ecosystem must be plain, wren, heron or crane")
			return p
		}
		p.Ecosystem = ecosystem
	}
	return p
}

func (o object) version(name string, ecosystem version.Ecosystem) version.Version {
	text, _ := o.value(name).(string)
	v, err := version.Parse(ecosystem, text)
	if err != nil {
		o.check.fail(name + " must be a version of its ecosystem")
	}
	return v
}

// bearer returns the token of an Authorization header.
func bearer(header string) (string, bool) {
	scheme, token, ok := strings.Cut(header, " ")
	return token, ok && strings.EqualFold(scheme, "Bearer") && token != ""
}

// bound reads an end of a range: a version, or null for unbounded.
func (o object) bound(name string, ecosystem version.Ecosystem) *version.Version {
	if o.value(name) == nil {
		return nil
	}
	v := o.version(name, ecosystem)
	return &v
}
