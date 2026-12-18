package collection_mutable

// Allocation tests for HashSet and HashMap: once a set or map has grown to a
// size, adding, putting, removing and clearing within that size allocate
// nothing.

import "testing"

const allocSize = 1000

func allocKeys() []int {
	keys := make([]int, allocSize)
	for i := range keys {
		keys[i] = (i * 7919) % allocSize
	}
	return keys
}

func TestHashSetRefillAfterClearDoesNotAllocate(t *testing.T) {
	keys := allocKeys()
	s := fillHashSet(keys)
	allocs := testing.AllocsPerRun(20, func() {
		s.Clear()
		for _, k := range keys {
			s.Add(k)
		}
	})
	if allocs != 0 {
		t.Errorf("Clear then Add of %d elements: %v allocations, want 0", allocSize, allocs)
	}
	if s.Size() != allocSize {
		t.Errorf("Size() = %d, want %d", s.Size(), allocSize)
	}
}

func TestHashSetAddRemoveChurnDoesNotAllocate(t *testing.T) {
	keys := allocKeys()
	s := fillHashSet(keys[:allocSize/2])
	allocs := testing.AllocsPerRun(20, func() {
		for _, k := range keys[allocSize/2:] {
			s.Add(k)
		}
		for _, k := range keys[allocSize/2:] {
			s.Remove(k)
		}
	})
	if allocs != 0 {
		t.Errorf("Add then Remove of %d elements: %v allocations, want 0", allocSize/2, allocs)
	}
	if s.Size() != allocSize/2 {
		t.Errorf("Size() = %d, want %d", s.Size(), allocSize/2)
	}
}

func TestHashMapRefillAfterClearDoesNotAllocate(t *testing.T) {
	keys := allocKeys()
	m := fillHashMap(keys)
	allocs := testing.AllocsPerRun(20, func() {
		m.Clear()
		for _, k := range keys {
			m.Put(k, k)
		}
	})
	if allocs != 0 {
		t.Errorf("Clear then Put of %d keys: %v allocations, want 0", allocSize, allocs)
	}
	if m.Size() != allocSize {
		t.Errorf("Size() = %d, want %d", m.Size(), allocSize)
	}
}

func TestHashMapPutRemoveChurnDoesNotAllocate(t *testing.T) {
	keys := allocKeys()
	m := fillHashMap(keys[:allocSize/2])
	allocs := testing.AllocsPerRun(20, func() {
		for _, k := range keys[allocSize/2:] {
			m.GetOrElseUpdate(k, func() int { return k })
		}
		for _, k := range keys[allocSize/2:] {
			m.Remove(k)
		}
	})
	if allocs != 0 {
		t.Errorf("GetOrElseUpdate then Remove of %d keys: %v allocations, want 0", allocSize/2, allocs)
	}
	if m.Size() != allocSize/2 {
		t.Errorf("Size() = %d, want %d", m.Size(), allocSize/2)
	}
}
