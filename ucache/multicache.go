package ucache

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"sync"
	"time"

	"github.com/dgryski/go-farm"
	"github.com/kordax/basic-utils/v4/uconst"
	"github.com/kordax/basic-utils/v4/uopt"
)

type multiCacheEntry[K CompositeKey, T any] struct {
	key       K
	values    []T
	updatedAt time.Time
	changed   bool
}

func findMultiCacheEntry[K CompositeKey, T any](entries []*multiCacheEntry[K, T], key K) *multiCacheEntry[K, T] {
	for _, entry := range entries {
		if entry.key.Equals(key) {
			return entry
		}
	}
	return nil
}

type treeCacheNode[K CompositeKey, T uconst.Comparable] struct {
	children map[int64]*treeCacheNode[K, T]
	entries  []*multiCacheEntry[K, T]
}

func (n *treeCacheNode[K, T]) node(keys []uconst.Unique, create bool) *treeCacheNode[K, T] {
	for _, key := range keys {
		hash := key.Key()
		child := n.children[hash]
		if child == nil {
			if !create {
				return nil
			}
			if n.children == nil {
				n.children = make(map[int64]*treeCacheNode[K, T])
			}
			child = &treeCacheNode[K, T]{}
			n.children[hash] = child
		}
		n = child
	}
	return n
}

func (n *treeCacheNode[K, T]) visitEntries(visit func(*multiCacheEntry[K, T])) {
	for _, entry := range n.entries {
		visit(entry)
	}
	for _, child := range n.children {
		child.visitEntries(visit)
	}
}

func (n *treeCacheNode[K, T]) drop(keys []uconst.Unique) bool {
	hash := keys[0].Key()
	child := n.children[hash]
	if child == nil {
		return false
	}
	if len(keys) == 1 {
		child.visitEntries(func(entry *multiCacheEntry[K, T]) { entry.changed = false })
		delete(n.children, hash)
	} else {
		if !child.drop(keys[1:]) {
			return false
		}
		if len(child.entries) == 0 && len(child.children) == 0 {
			delete(n.children, hash)
		}
	}
	if len(n.children) == 0 {
		n.children = nil
	}
	return true
}

func (n *treeCacheNode[K, T]) removeExpired(now time.Time, ttl time.Duration) int {
	removed := 0
	n.entries = slices.DeleteFunc(n.entries, func(entry *multiCacheEntry[K, T]) bool {
		if now.Sub(entry.updatedAt) <= ttl {
			return false
		}
		entry.changed = false
		removed++
		return true
	})
	if len(n.entries) == 0 {
		n.entries = nil
	}
	for hash, child := range n.children {
		removed += child.removeExpired(now, ttl)
		if len(child.entries) == 0 && len(child.children) == 0 {
			delete(n.children, hash)
		}
	}
	if len(n.children) == 0 {
		n.children = nil
	}
	return removed
}

// The MultiCache interface defines a set of methods for a generic cache implementation.
// This interface supports setting, getting, and managing cache entries with composite keys.
// It stores multiple values per key and supports prefix lookups in the tree implementation.
type MultiCache[K CompositeKey, T any] interface {
	// Put inserts a new value(s) into the cache associated with the given key.
	// If the key already exists in the cache, it appends the new value(s) to the existing values.
	// This operation is relatively fast for shallow depth keys, but becomes slower as the depth increases.
	Put(key K, values ...T)

	// Set inserts a new value(s) into the cache associated with the given key.
	// If the key already exists in the cache, this method will overwrite the existing values.
	Set(key K, values ...T)

	// Get retrieves the value(s) associated with the given key from the cache.
	// If the key is not found, it returns an empty slice.
	// Retrieval is fast, especially for shallow depth keys.
	// Supports retrieving a value using a broader key (e.g., [1, 2]) or a full/shallow key (e.g., [1, 2, 3, 4])
	Get(key K) []T

	// Changes returns a slice of keys that have been modified in the cache.
	// This method provides a way to track changes made to the cache, useful for scenarios like cache syncing.
	// Cache changes will be updated only on modifying operations, meaning that in-fact, changes contain all the present keys.
	Changes() []K

	// Keys returns a snapshot of all currently stored keys.
	Keys() []K

	// Drop removes all entries from the cache.
	// This is a complete reset of the cache, useful when you want to clear the cache and start fresh.
	Drop()

	// DropKey removes the value(s) associated with the given key from the cache.
	DropKey(key K)

	// Outdated checks if a given key or the entire cache is outdated based on the TTL.
	// If no key is provided it checks the last updated time of the entire cache.
	// If a key is provided and found, it checks the last updated time of that specific key.
	// If key was not found returns false.
	Outdated(key uopt.Opt[K]) bool

	// PutQuietly behaves like the Put method but does not update the cache state or add any changes to the cache, making it
	// much faster alternative to Put and Set.
	// This method is useful when you want to add values to the cache without triggering any side effects.
	PutQuietly(key K, values ...T)
}

// InMemoryTreeMultiCache provides an in-memory caching mechanism with support for compound keys.
// The cache leverages tree-like structures to store and organize data, allowing efficient
// operations even with composite keys. The cache supports optional TTL (time-to-live) for entries,
// ensuring that outdated entries can be identified and potentially purged. Concurrency-safe
// operations are ensured through the use of a mutex.
//
// Benchmark insights:
// - Put operation performance is fast for shallow depth keys but slows down as the depth increases.
// - Get operation is particularly efficient, especially for shallow depth keys.
// - Set operation's performance is consistent regardless of the depth of the key.
// TTL parameter in cache doesn't automatically clean up all the entries.
// Use ManagedMultiCache wrapper to automatically manage outdated keys.
type InMemoryTreeMultiCache[K CompositeKey, T uconst.Comparable] struct {
	root        treeCacheNode[K, T]
	changes     []*multiCacheEntry[K, T]
	lastUpdated time.Time
	ttl         *time.Duration

	vMtx sync.Mutex
}

// NewInMemoryTreeMultiCache creates a cache with prefix lookups and an optional TTL.
func NewInMemoryTreeMultiCache[K CompositeKey, T uconst.Comparable](ttl uopt.Opt[time.Duration]) MultiCache[K, T] {
	c := &InMemoryTreeMultiCache[K, T]{changes: make([]*multiCacheEntry[K, T], 0)}
	c.SetTTL(ttl)
	return c
}

func (c *InMemoryTreeMultiCache[K, T]) SetTTL(ttl uopt.Opt[time.Duration]) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.ttl = nil
	if ttl.Present() {
		duration := ttl.OrElse(0)
		c.ttl = &duration
	}
}

// Put adds values under the given key and tracks the key in Changes.
func (c *InMemoryTreeMultiCache[K, T]) Put(key K, values ...T) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.put(key, key.Keys(), true, values)
}

// Set replaces the entries under the given prefix with the provided values.
func (c *InMemoryTreeMultiCache[K, T]) Set(key K, values ...T) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	keys := key.Keys()
	c.dropKey(keys)
	c.put(key, keys, true, values)
}

// PutQuietly adds values without adding the key to Changes.
func (c *InMemoryTreeMultiCache[K, T]) PutQuietly(key K, values ...T) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.put(key, key.Keys(), false, values)
}

func (c *InMemoryTreeMultiCache[K, T]) put(key K, keys []uconst.Unique, track bool, values []T) {
	if len(keys) == 0 {
		return
	}
	node := c.root.node(keys, len(values) != 0)
	if node == nil {
		return
	}
	entry := findMultiCacheEntry(node.entries, key)
	if entry == nil {
		if len(values) == 0 {
			return
		}
		entry = &multiCacheEntry[K, T]{key: key}
		node.entries = append(node.entries, entry)
	}
	for _, value := range values {
		i := slices.IndexFunc(entry.values, func(existing T) bool { return existing.Equals(value) })
		if i >= 0 {
			entry.values[i] = value
		} else {
			entry.values = append(entry.values, value)
		}
	}
	if track && !entry.changed {
		entry.changed = true
		c.changes = append(c.changes, entry)
	}
	entry.updatedAt = time.Now()
	c.lastUpdated = entry.updatedAt
}

// Get returns the values stored at the prefix and its descendants.
func (c *InMemoryTreeMultiCache[K, T]) Get(key K) []T {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()

	result := make([]T, 0)
	keys := key.Keys()
	if len(keys) == 0 {
		return result
	}
	if node := c.root.node(keys, false); node != nil {
		node.visitEntries(func(entry *multiCacheEntry[K, T]) {
			result = append(result, entry.values...)
		})
	}
	return result
}

// Changes returns a snapshot of the tracked keys.
func (c *InMemoryTreeMultiCache[K, T]) Changes() []K {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	if c.changes == nil {
		return nil
	}
	result := make([]K, 0, len(c.changes))
	for _, entry := range c.changes {
		result = append(result, entry.key)
	}
	return result
}

func (c *InMemoryTreeMultiCache[K, T]) Keys() []K {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()

	result := make([]K, 0)
	c.root.visitEntries(func(entry *multiCacheEntry[K, T]) {
		result = append(result, entry.key)
	})
	return result
}

// Drop removes all entries from the cache.
func (c *InMemoryTreeMultiCache[K, T]) Drop() {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.root = treeCacheNode[K, T]{}
	c.changes = nil
}

// DropKey removes the entries under the given prefix.
func (c *InMemoryTreeMultiCache[K, T]) DropKey(key K) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.dropKey(key.Keys())
}

func (c *InMemoryTreeMultiCache[K, T]) dropKey(keys []uconst.Unique) {
	if len(keys) > 0 && c.root.drop(keys) {
		c.compactChanges()
	}
}

func (c *InMemoryTreeMultiCache[K, T]) compactChanges() {
	c.changes = slices.DeleteFunc(c.changes, func(entry *multiCacheEntry[K, T]) bool {
		return !entry.changed
	})
	if len(c.changes) == 0 {
		c.changes = nil
	}
}

// Outdated checks the TTL of the given key, or the last update to the cache if no key is given.
func (c *InMemoryTreeMultiCache[K, T]) Outdated(key uopt.Opt[K]) bool {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	if c.ttl == nil {
		return false
	}
	k := key.Get()
	if k == nil {
		return time.Since(c.lastUpdated) > *c.ttl
	}
	if node := c.root.node((*k).Keys(), false); node != nil {
		if entry := findMultiCacheEntry(node.entries, *k); entry != nil {
			return time.Since(entry.updatedAt) > *c.ttl
		}
	}
	return true
}

func (c *InMemoryTreeMultiCache[K, T]) removeOutdated() int {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	if c.ttl == nil {
		return 0
	}
	removed := c.root.removeExpired(time.Now(), *c.ttl)
	if removed > 0 {
		c.compactChanges()
	}
	return removed
}

// InMemoryHashMapMultiCache provides an in-memory caching mechanism using hashmaps.
// Unlike InMemoryHashMapCache, it stores multiple values per key.
// This cache structure translates composite keys into a hash value using a user-provided
// hashing function. The cache supports optional TTL (time-to-live) for entries (Please read below regarding clean up.)
// Concurrency-safe operations are ensured through the use of a mutex.
// Unlike InMemoryTreeMultiCache, it doesn't support a hierarchy for keys, so each key is unique.
// - Setting a more specific key (e.g., [1, 2, 3, 4]) WILL NOT replace the value of a broader key (e.g., [1, 2, 3]).
// - Deleting a specific key or a parent key (e.g., [1, 2]) will not affect the other one.
//
// Performance Comparison with InMemoryTreeMultiCache:
// - Insertions: InMemoryTreeMultiCache is slightly faster for single-depth insertions and significantly faster for deeper depths.
// - Retrievals: InMemoryHashMapMultiCache (especially with FarmHash) is faster for both single-depth and deeper retrievals.
// - Setting Values: Performance is relatively close between the two, with minor variations.
//
// The choice between InMemoryTreeMultiCache and InMemoryHashMapMultiCache would depend on the specific use case,
// especially the depth of the keys and the frequency of retrieval operations.
// TTL parameter in cache doesn't automatically clean up all the entries.
// Use ManagedMultiCache wrapper to automatically manage outdated keys.
type InMemoryHashMapMultiCache[K CompositeKey, T any, H comparable] struct {
	values      map[H][]*multiCacheEntry[K, T]
	lastUpdated time.Time
	ttl         *time.Duration

	toHash func(keys []uconst.Unique) H
	vMtx   sync.Mutex
}

// NewInMemoryHashMapMultiCache creates a cache using the given hash function and optional TTL.
func NewInMemoryHashMapMultiCache[K CompositeKey, T any, H comparable](toHash func(keys []uconst.Unique) H, ttl uopt.Opt[time.Duration]) *InMemoryHashMapMultiCache[K, T, H] {
	c := &InMemoryHashMapMultiCache[K, T, H]{
		values: make(map[H][]*multiCacheEntry[K, T]),
		toHash: toHash,
	}
	c.SetTTL(ttl)
	return c
}

func (c *InMemoryHashMapMultiCache[K, T, H]) SetTTL(ttl uopt.Opt[time.Duration]) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.ttl = nil
	if ttl.Present() {
		duration := ttl.OrElse(0)
		c.ttl = &duration
	}
}

// NewDefaultHashMapMultiCache creates a new instance of the InMemoryHashMapMultiCache using SHA256 as the hashing algorithm.
func NewDefaultHashMapMultiCache[K CompositeKey, T uconst.Comparable](ttl uopt.Opt[time.Duration]) *InMemoryHashMapMultiCache[K, T, uint64] {
	return NewFarmHashMapMultiCache[K, T](ttl)
}

func NewFarmHashMapMultiCache[K CompositeKey, T uconst.Comparable](ttl uopt.Opt[time.Duration]) *InMemoryHashMapMultiCache[K, T, uint64] {
	return NewInMemoryHashMapMultiCache[K, T, uint64](func(keys []uconst.Unique) uint64 {
		buffer := new(bytes.Buffer)
		arr := make([]byte, 0)
		for _, hash := range keys {
			arr = append(arr, intToBytes(buffer, hash.Key())...)
		}

		return farm.Hash64(arr)
	}, ttl)
}

func NewSha256HashMapMultiCache[K CompositeKey, T uconst.Comparable](ttl uopt.Opt[time.Duration]) MultiCache[K, T] {
	return NewInMemoryHashMapMultiCache[K, T, string](func(keys []uconst.Unique) string {
		buffer := new(bytes.Buffer)
		arr := make([]byte, 0)
		for _, hash := range keys {
			arr = append(arr, intToBytes(buffer, hash.Key())...)
		}

		h := sha256.New()
		h.Write(arr)

		return string(h.Sum(nil))
	}, ttl)
}

// Put appends values to the given key and tracks it in Changes.
func (c *InMemoryHashMapMultiCache[K, T, H]) Put(key K, values ...T) {
	if len(values) == 0 {
		return
	}
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	entry := c.putEntry(key)
	entry.values = append(entry.values, values...)
	entry.changed = true
}

// Set replaces the values at the given key and tracks it in Changes.
func (c *InMemoryHashMapMultiCache[K, T, H]) Set(key K, values ...T) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	entry := c.putEntry(key)
	entry.values = append([]T(nil), values...)
	entry.changed = true
}

// PutQuietly appends values without adding the key to Changes.
func (c *InMemoryHashMapMultiCache[K, T, H]) PutQuietly(key K, values ...T) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	entry := c.putEntry(key)
	entry.values = append(entry.values, values...)
}

func (c *InMemoryHashMapMultiCache[K, T, H]) putEntry(key K) *multiCacheEntry[K, T] {
	hash := c.toHash(key.Keys())
	entry := findMultiCacheEntry(c.values[hash], key)
	if entry == nil {
		entry = &multiCacheEntry[K, T]{key: key}
		c.values[hash] = append(c.values[hash], entry)
	}
	entry.updatedAt = time.Now()
	c.lastUpdated = entry.updatedAt
	return entry
}

// Get returns a copy of the values in the key's hash bucket.
func (c *InMemoryHashMapMultiCache[K, T, H]) Get(key K) []T {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	entries := c.values[c.toHash(key.Keys())]
	if len(entries) == 1 {
		return slices.Clone(entries[0].values)
	}
	var result []T
	for _, entry := range entries {
		result = append(result, entry.values...)
	}
	return result
}

// Changes returns a snapshot of the tracked keys.
func (c *InMemoryHashMapMultiCache[K, T, H]) Changes() []K {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()

	result := make([]K, 0, len(c.values))
	for _, bucket := range c.values {
		for _, entry := range bucket {
			if entry.changed {
				result = append(result, entry.key)
			}
		}
	}
	return result
}

func (c *InMemoryHashMapMultiCache[K, T, H]) Keys() []K {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()

	result := make([]K, 0, len(c.values))
	for _, bucket := range c.values {
		for _, entry := range bucket {
			result = append(result, entry.key)
		}
	}
	return result
}

func (c *InMemoryHashMapMultiCache[K, T, H]) Drop() {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.values = make(map[H][]*multiCacheEntry[K, T])
}

func (c *InMemoryHashMapMultiCache[K, T, H]) DropKey(key K) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	hash := c.toHash(key.Keys())
	bucket := slices.DeleteFunc(c.values[hash], func(entry *multiCacheEntry[K, T]) bool {
		return entry.key.Equals(key)
	})
	if len(bucket) == 0 {
		delete(c.values, hash)
	} else {
		c.values[hash] = bucket
	}
}

// Outdated checks the TTL of the given key, or the last update to the cache if no key is given.
func (c *InMemoryHashMapMultiCache[K, T, H]) Outdated(key uopt.Opt[K]) bool {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	if c.ttl == nil {
		return false
	}
	k := key.Get()
	if k == nil {
		return time.Since(c.lastUpdated) > *c.ttl
	}
	entry := findMultiCacheEntry(c.values[c.toHash((*k).Keys())], *k)
	return entry == nil || time.Since(entry.updatedAt) > *c.ttl
}

func (c *InMemoryHashMapMultiCache[K, T, H]) RemoveOutdated() int {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	if c.ttl == nil {
		return 0
	}

	now := time.Now()
	removed := 0
	for hash, entries := range c.values {
		bucket := slices.DeleteFunc(entries, func(entry *multiCacheEntry[K, T]) bool {
			return now.Sub(entry.updatedAt) > *c.ttl
		})
		removed += len(entries) - len(bucket)
		if len(bucket) == 0 {
			delete(c.values, hash)
		} else {
			c.values[hash] = bucket
		}
	}
	return removed
}

func intToBytes(buffer *bytes.Buffer, num int64) []byte {
	buffer.Reset()
	_ = binary.Write(buffer, binary.LittleEndian, num)

	return buffer.Bytes()
}
