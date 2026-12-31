package std

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

type copyNode struct {
	calls *int
}

// Copy counts its calls, so a test can tell whether std.Copy invoked it.
func (n copyNode) Copy() copyNode {
	*n.calls++
	return n
}

type copyHolder struct {
	Node *copyNode
}

type anyCopyNode struct {
	calls *int
}

// Copy returns an interface, so its result type alone does not show that it
// copies the pointee rather than the pointer.
func (n anyCopyNode) Copy() any {
	*n.calls++
	return n
}

type anyCopyHolder struct {
	Node *anyCopyNode
}

// TestCopyPointerSkipsPointeeCopy guards that std.Copy leaves a pointer as it
// is without calling its pointee's value-receiver Copy, which is in the
// pointer's method set but copies the pointee. Calling it copied the
// whole pointee — every node of a linked structure — only to drop the result,
// and in a struct without a Copy of its own it tried to store the pointee in
// the pointer field, which panicked.
func TestCopyPointerSkipsPointeeCopy(t *testing.T) {
	calls := 0
	node := &copyNode{calls: &calls}

	assert.Same(t, node, Copy(node))
	assert.Same(t, node, Copy[any](node).(*copyNode))
	assert.Same(t, node, Copy(copyHolder{Node: node}).Node)
	assert.Equal(t, 0, calls)

	assert.Equal(t, *node, Copy(*node))
	assert.Equal(t, 1, calls)

	anyCalls := 0
	anyNode := &anyCopyNode{calls: &anyCalls}

	assert.Same(t, anyNode, Copy[any](anyNode).(*anyCopyNode))
	assert.Same(t, anyNode, Copy(anyCopyHolder{Node: anyNode}).Node)
	assert.Equal(t, 0, anyCalls)
}

type labelCopy struct{ Label string }

// Copy returns an interface; its result is a labelCopy marked as copied.
func (c labelCopy) Copy() any { return labelCopy{Label: c.Label + " copied"} }

func (c labelCopy) String() string { return c.Label }

type strayCopy struct{ Label string }

// Copy returns a value of another type, which std.Copy must not put in place
// of a strayCopy.
func (c strayCopy) Copy() any { return "not a strayCopy" }

// TestCopyReflectedCopyResult guards which result of a Copy method found by
// reflection std.Copy returns: one its type argument accepts (the value's own
// type, or an interface it implements), and otherwise the value copied field
// by field.
func TestCopyReflectedCopyResult(t *testing.T) {
	assert.Equal(t, labelCopy{Label: "a copied"}, Copy(labelCopy{Label: "a"}))
	assert.Equal(t, labelCopy{Label: "b copied"}, Copy[fmt.Stringer](labelCopy{Label: "b"}))
	assert.Equal(t, labelCopy{Label: "c copied"}, Copy[any](labelCopy{Label: "c"}))
	assert.Equal(t, strayCopy{Label: "d"}, Copy(strayCopy{Label: "d"}))
}

type goState struct {
	Label  labelCopy
	Err    error
	Any    any
	hidden []int
	stamp  time.Time
}

// TestCopyKeepsUnexportedState guards the copy of a Go struct with no Copy of
// its own: its unexported fields are carried as an assignment carries them,
// its exported ones are copied, and a nil interface field stays nil.
func TestCopyKeepsUnexportedState(t *testing.T) {
	at := time.Date(2024, time.March, 5, 1, 2, 3, 4, time.UTC)
	assert.Equal(t, at, Copy(at))
	assert.Equal(t, at, Copy[any](at))

	src := goState{Label: labelCopy{Label: "a"}, hidden: []int{1, 2}, stamp: at}
	got := Copy(src)
	assert.Equal(t, goState{Label: labelCopy{Label: "a copied"}, hidden: []int{1, 2}, stamp: at}, got)
	assert.Equal(t, "a", src.Label.Label)

	// A Copy returning another type than the field's is not used.
	type stray struct{ S strayCopy }
	assert.Equal(t, stray{S: strayCopy{Label: "d"}}, Copy(stray{S: strayCopy{Label: "d"}}))

	src.Err, src.Any = errors.New("boom"), labelCopy{Label: "b"}
	got = Copy(src)
	assert.Equal(t, src.Err, got.Err)
	assert.Equal(t, labelCopy{Label: "b copied"}, got.Any)
}

type goLocked struct {
	N  int
	mu sync.Mutex
}

// TestCopyStartsNoCopyValuesFresh guards that a value that must not be copied
// (GALA-E0053) is not carried into the copy: the copy of a locked mutex is
// unlocked, and the copy of a used strings.Builder can be written to.
func TestCopyStartsNoCopyValuesFresh(t *testing.T) {
	mu := &sync.Mutex{}
	mu.Lock()
	muCopy := copiedInto[sync.Mutex](mu)
	assert.True(t, muCopy.TryLock())

	locked := &goLocked{N: 3}
	locked.mu.Lock()
	lockedCopy := copiedInto[goLocked](locked)
	assert.Equal(t, 3, lockedCopy.N)
	assert.True(t, lockedCopy.mu.TryLock())

	sb := &strings.Builder{}
	sb.WriteString("a")
	sbCopy := copiedInto[strings.Builder](sb)
	assert.NotPanics(t, func() { sbCopy.WriteString("b") })

	for _, tc := range []struct {
		typ  reflect.Type
		want bool
	}{
		{reflect.TypeFor[sync.WaitGroup](), true},
		{reflect.TypeFor[atomic.Int64](), true},
		{reflect.TypeFor[struct{ m [2]sync.RWMutex }](), true},
		{reflect.TypeFor[struct{ m *sync.Mutex }](), false},
		{reflect.TypeFor[time.Time](), false},
		{reflect.TypeFor[goState](), false},
	} {
		assert.Equal(t, tc.want, mustNotCopy(tc.typ), tc.typ)
	}
}

// copiedInto returns a pointer to Copy(*v), copied by reflection so that go vet
// does not report the copy of a lock, which is what is tested.
func copiedInto[T any](v *T) *T {
	out := reflect.New(reflect.TypeFor[T]())
	if copied, ok := copyAny(reflect.ValueOf(v).Elem().Interface(), reflect.TypeFor[T]()); ok {
		out.Elem().Set(reflect.ValueOf(copied))
	}
	return out.Interface().(*T)
}
