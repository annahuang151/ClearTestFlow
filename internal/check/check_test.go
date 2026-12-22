package check

import "testing"

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		actual   any
		op       string
		expected any
		found    bool
		want     bool
	}{
		{200.0, "equals", "200", true, true},
		{"PAID", "equals", "NEW", true, false},
		{"PAID", "notEquals", "NEW", true, true},
		{"hello world", "contains", "world", true, true},
		{[]any{1.0, 2.0}, "contains", "2", true, true},
		{"10", "greaterThan", "9", true, true},
		{"abc", "greaterThan", "9", true, false},
		{"", "isEmpty", "", true, true},
		{nil, "exists", "", false, false},
		{nil, "notExists", "", false, true},
		{nil, "equals", "", false, false},
	} {
		got, err := Compare(c.actual, c.op, c.expected, c.found)
		if err != nil || got != c.want {
			t.Errorf("%v %s %v: got %v %v", c.actual, c.op, c.expected, got, err)
		}
	}
}
