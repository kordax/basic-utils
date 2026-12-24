/*
 * @kordax
 * Copyright (c) 2024.
 */

package uset

// SynchronizedHashSet is a thread-safe wrapper around a shared HashSet.
type SynchronizedHashSet[T comparable] struct {
	hs *HashSet[T]
}

func NewSynchronizedHashSet[T comparable](values ...T) *SynchronizedHashSet[T] {
	return &SynchronizedHashSet[T]{hs: NewHashSet[T](values...)}
}

// NewSynchronizedHashSetFromSet shares data and synchronization with hs.
func NewSynchronizedHashSetFromSet[T comparable](hs *HashSet[T]) *SynchronizedHashSet[T] {
	return &SynchronizedHashSet[T]{hs: hs}
}

func (s *SynchronizedHashSet[T]) Add(value T) bool {
	return s.hs.Add(value)
}

func (s *SynchronizedHashSet[T]) Contains(value T) bool {
	return s.hs.Contains(value)
}

func (s *SynchronizedHashSet[T]) Remove(value T) bool {
	return s.hs.Remove(value)
}

func (s *SynchronizedHashSet[T]) Size() int {
	return s.hs.Size()
}

func (s *SynchronizedHashSet[T]) Clear() {
	s.hs.Clear()
}

// Values retrieves all the values.
func (s *SynchronizedHashSet[T]) Values() []T {
	return s.hs.Values()
}
