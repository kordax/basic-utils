/*
 * @kordax
 * Copyright (c) 2024.
 */

package uset

import (
	"sync"

	"github.com/kordax/basic-utils/v4/umap"
)

// HashSet is a generic set data structure that ensures all elements are unique.
// A HashSet is safe for concurrent use.
// Membership follows Go equality. Non-reflexive values such as NaN can only be cleared.
type HashSet[T comparable] struct {
	mu *sync.RWMutex
	m  map[T]dummy
}

// Copies of a zero-value set may share the map, so they must use the same lock.
var zeroHashSetMutex sync.RWMutex

func (s *HashSet[T]) mutex() *sync.RWMutex {
	if s.mu == nil {
		return &zeroHashSetMutex
	}
	return s.mu
}

// NewHashSet creates a new instance of HashSet with initial capacity equal to values length.
func NewHashSet[T comparable](values ...T) *HashSet[T] {
	m := make(map[T]dummy, len(values))
	for _, v := range values {
		m[v] = def
	}

	return &HashSet[T]{mu: new(sync.RWMutex), m: m}
}

// NewHashSetWithSize creates a new instance of HashSet with a specified initial size.
func NewHashSetWithSize[T comparable](size int) *HashSet[T] {
	return &HashSet[T]{mu: new(sync.RWMutex), m: make(map[T]dummy, size)}
}

// Add inserts a value into the set and returns true if the value was not already present.
func (s *HashSet[T]) Add(value T) bool {
	mu := s.mutex()
	mu.Lock()
	defer mu.Unlock()

	if s.m == nil {
		s.m = make(map[T]dummy)
	}

	if _, exists := s.m[value]; exists {
		return false
	}

	s.m[value] = def
	return true
}

// Contains checks if a value is present in the set.
func (s *HashSet[T]) Contains(value T) bool {
	mu := s.mutex()
	mu.RLock()
	defer mu.RUnlock()

	if s.m == nil {
		return false
	}

	_, exists := s.m[value]
	return exists
}

// Remove deletes a value from the set and returns true if the value was present.
func (s *HashSet[T]) Remove(value T) bool {
	mu := s.mutex()
	mu.Lock()
	defer mu.Unlock()

	if s.m == nil {
		return false
	}

	if _, exists := s.m[value]; exists {
		delete(s.m, value)
		return true
	}

	return false
}

// Size returns the number of elements in the set.
func (s *HashSet[T]) Size() int {
	mu := s.mutex()
	mu.RLock()
	defer mu.RUnlock()

	return len(s.m)
}

// Clear removes all elements from the set.
func (s *HashSet[T]) Clear() {
	mu := s.mutex()
	mu.Lock()
	defer mu.Unlock()

	s.m = nil
}

// Values retrieves all the values.
func (s *HashSet[T]) Values() []T {
	mu := s.mutex()
	mu.RLock()
	defer mu.RUnlock()

	return umap.Keys(s.m)
}
