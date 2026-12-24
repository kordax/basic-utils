/*
 * @kordax
 * Copyright (c) 2024.
 */

package umap

import (
	"iter"

	"golang.org/x/exp/maps"
)

type void struct{}

var dummy void

// UniqueMultiMap is a generic data structure that implements a multi-value map,
// where each key K can be associated with multiple unique values of type V.
//
// This implementation ensures that there are no duplicate values under the same key,
// as values are stored in a secondary map where the hash code of each value serves
// as the key, and the value itself as the map value. This approach effectively
// prevents storing duplicate values under the same key.
//
// Usage:
// This map is particularly useful in scenarios where it is necessary to maintain a
// collection of unique items (like a set) for each key, but unlike a traditional set,
// it organizes these items by their hash codes to speed up checks for duplicates,
// insertion, and deletion.
//
// Callers must synchronize concurrent access.
// This map does not preserve the order of insertion and cannot store multiple
// identical items under the same key. It is optimized for scenarios where quick
// lookup, insertion, and deletion of items are required, and where each item can be
// uniquely identified by a hash code.
type UniqueMultiMap[K comparable, V comparable] struct {
	store map[K]map[V]void
}

func NewUniqueMultiMap[K comparable, V comparable]() *UniqueMultiMap[K, V] {
	return &UniqueMultiMap[K, V]{
		store: make(map[K]map[V]void),
	}
}

func (m *UniqueMultiMap[K, V]) Get(key K) ([]V, bool) {
	hashMap, ok := m.store[key]
	if !ok {
		return nil, false
	}

	values := make([]V, 0, len(hashMap))
	for value := range hashMap {
		values = append(values, value)
	}

	return values, true
}

func (m *UniqueMultiMap[K, V]) Set(key K, values ...V) int {
	addedCount := 0
	m.store[key] = make(map[V]void)
	ref := m.store[key]
	for _, value := range values {
		if _, exists := ref[value]; !exists {
			ref[value] = dummy
			addedCount++
		}
	}

	return addedCount
}

func (m *UniqueMultiMap[K, V]) Append(key K, values ...V) int {
	hashMap := m.store[key]
	if hashMap == nil {
		hashMap = make(map[V]void)
		m.store[key] = hashMap
	}

	addedCount := 0
	for _, value := range values {
		if _, found := hashMap[value]; !found {
			hashMap[value] = dummy
			addedCount++
		}
	}

	return addedCount
}

func (m *UniqueMultiMap[K, V]) Remove(key K, predicate func(v V) bool) int {
	hashMap, exists := m.store[key]
	if !exists {
		return 0
	}

	removalCount := 0
	var keptNonReflexive map[V]void
	var rebuild bool
	for value := range hashMap {
		if predicate(value) {
			if value == value {
				delete(hashMap, value)
			} else {
				// Go map deletion cannot find keys such as NaN.
				rebuild = true
			}
			removalCount++
		} else if value != value {
			if keptNonReflexive == nil {
				keptNonReflexive = make(map[V]void)
			}
			keptNonReflexive[value] = dummy
		}
	}

	if rebuild {
		m.store[key] = addReflexiveEntries(keptNonReflexive, hashMap)
	} else if len(hashMap) == 0 {
		m.store[key] = nil
	}

	return removalCount
}

func (m *UniqueMultiMap[K, V]) Clear(key K) bool {
	_, exists := m.store[key]
	if exists {
		delete(m.store, key)
		return true
	}

	return false
}

func (m *UniqueMultiMap[K, V]) Iterator() iter.Seq2[K, []V] {
	return func(yield func(K, []V) bool) {
		for i, inm := range m.store {
			if !yield(i, maps.Keys(inm)) {
				return
			}
		}
	}
}
