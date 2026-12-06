package outcome_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/faustbrian/go-retry/v3/outcome"
)

// FuzzClassOfNeverInventsAClass builds wrap and join trees from the input and
// checks ClassOf against an independent model: a tree with an unclassified
// leaf that no classification covers is always Unknown.
func FuzzClassOfNeverInventsAClass(f *testing.F) {
	f.Add([]byte{0, 1, 2})
	f.Add([]byte{3, 3, 7, 4, 9})
	f.Add([]byte{6, 1, 6, 2, 5})
	f.Fuzz(func(t *testing.T, program []byte) {
		if len(program) > 64 {
			program = program[:64]
		}
		want, err := build(program)
		if got := outcome.ClassOf(err); got != want {
			t.Fatalf("ClassOf(%v) = %v, want %v", err, got, want)
		}
	})
}

// build interprets program as a stack machine. Opcodes 0-4 push a leaf
// classified with that class, 5 pushes an unclassified leaf, 6 wraps the top
// with %w, 7 joins the top two, and 8-12 classify the top with class op-8.
// It returns the class the package contract requires and the root.
func build(program []byte) (outcome.Class, error) {
	type node struct {
		err   error
		class outcome.Class
	}
	stack := []node{{errors.New("seed"), outcome.Unknown}}
	for _, op := range program {
		op %= 13
		top := stack[len(stack)-1]
		switch {
		case op <= 4:
			class := outcome.Class(op)
			stack = append(stack, node{outcome.Classify(errors.New("leaf"), class), class})
		case op == 5:
			stack = append(stack, node{errors.New("plain"), outcome.Unknown})
		case op == 6:
			stack[len(stack)-1] = node{fmt.Errorf("wrap: %w", top.err), top.class}
		case op == 7 && len(stack) > 1:
			second := stack[len(stack)-2]
			class := outcome.Unknown
			if second.class == top.class {
				class = top.class
			}
			stack = append(stack[:len(stack)-2], node{errors.Join(second.err, top.err), class})
		case op >= 8:
			class := outcome.Class(op - 8)
			stack[len(stack)-1] = node{outcome.Classify(top.err, class), class}
		}
	}
	root := stack[len(stack)-1]
	return root.class, root.err
}
