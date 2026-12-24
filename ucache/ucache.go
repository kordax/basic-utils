/*
 * @kordax
 * Copyright (c) 2024.
 */

package ucache

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kordax/basic-utils/v4/uconst"
	"github.com/kordax/basic-utils/v4/uopt"
)

type BaseCache[K, T any] interface {
	// Set updates the cache value for the provided key. If the key already exists,
	// its previous value is removed before adding the new value. This method should be thread-safe.
	Set(key K, value T)

	// Get retrieves the value associated with the provided key from the cache.
	// It returns the value and a boolean indicating whether the key was found.
	// This method should be thread-safe. Get operation drops down change state of the item, meaning that item becomes
	// actual after Get operation.
	Get(key K) (*T, bool)

	// GetValue retrieves the value associated with the provided key without allocating a pointer result.
	GetValue(key K) (T, bool)

	// Changes returns a slice of keys that have been modified in the cache.
	// This method provides a way to track changes made to the cache, useful for scenarios like cache syncing.
	// Cache changes will be updated only on modifying operations, but not on Drop() call, meaning that in-fact, changes contain all the present keys.
	Changes() []K

	// Keys returns a snapshot of all currently stored keys.
	// This method is used by managed cleanup and should not depend on change tracking.
	Keys() []K

	// Drop completely clears the cache, removing all entries. This method should be thread-safe.
	Drop()

	// DropKey removes the value associated with the provided key from the cache. This method should be thread-safe.
	// This method also clears up changes associated with this key.
	DropKey(key K)

	// Outdated checks if the provided key or the entire cache (if no key is provided)
	// is outdated based on the set TTL (time-to-live). Returns true if outdated, false otherwise.
	// This method should be thread-safe.
	// If key was not found returns false.
	Outdated(key uopt.Opt[K]) bool

	// SetQuietly is an optimized method adds a value to the cache for the provided key but does so without
	// altering the change history. This method is useful when modifications should not trigger cache change diff.
	// This method should be thread-safe.
	// This operation is much faster and can be used to optimize cache performance in case you don't want to track changes.
	SetQuietly(key K, value T)
}

// The Cache interface defines a set of methods for a generic cache implementation.
// This interface supports setting, getting, and managing cache entries with composite keys.
// Unlike MultiCache, it is designed to handle only one value per key and does not support hierarchical composite keys.
type Cache[K uconst.Unique, T any] interface {
	BaseCache[K, T]
}

// The ComparableCache is the same as Cache, but is more generic and allows comparable keys.
type ComparableCache[K comparable, T any] interface {
	BaseCache[K, T]
}

type ttlConfigurable interface {
	SetTTL(ttl uopt.Opt[time.Duration])
}

type hashValueContainer[K uconst.Unique, T any] struct {
	key   K
	value T
}

// InMemoryHashMapCache provides an in-memory caching mechanism using hashmaps for single-value entries.
// Unlike InMemoryHashMapMultiCache, it stores only one value per key.
// This implementation supports linked-chain collision resolution, so at the worst it should be O(n) complexity.
// This structure translates composite keys into a hash value using a user-provided hashing function.
// Supports optional TTL for entries and ensures concurrency-safe operations using a mutex.
// TTL parameter in cache doesn't automatically clean up all the entries.
// Use ManagedCache wrapper to automatically manage outdated keys.
type InMemoryHashMapCache[K uconst.Unique, T any] struct {
	values  map[int64][]hashValueContainer[K, T]
	changes map[int64][]K

	lastUpdatedKeys map[int64][]keyContainer[K]
	lastUpdated     time.Time
	ttl             *time.Duration

	vMtx sync.RWMutex
}

// NewInMemoryHashMapCache creates a new instance of the InMemoryHashMapCache.
// It takes a hashing function to translate the composite keys to a desired hash type,
// and an optional time-to-live duration for the cache entries.
func NewInMemoryHashMapCache[K uconst.Unique, T any](ttl uopt.Opt[time.Duration]) *InMemoryHashMapCache[K, T] {
	c := &InMemoryHashMapCache[K, T]{
		values:          make(map[int64][]hashValueContainer[K, T]),
		changes:         make(map[int64][]K),
		lastUpdatedKeys: make(map[int64][]keyContainer[K]),
	}
	c.SetTTL(ttl)

	return c
}

func (c *InMemoryHashMapCache[K, T]) SetTTL(ttl uopt.Opt[time.Duration]) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()

	if ttl.Present() {
		t := ttl.OrElse(0)
		c.ttl = &t
		return
	}
	c.ttl = nil
}

// Set updates the cache value for the provided key. If the key already exists,
// its previous value are removed before adding the new value. The operation is thread-safe.
func (c *InMemoryHashMapCache[K, T]) Set(key K, value T) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.put(key, value)
	n := time.Now()
	c.setLastUpdatedKey(key, n)
	c.lastUpdated = n
}

func (c *InMemoryHashMapCache[K, T]) setLastUpdatedKey(key K, updatedAt time.Time) {
	hash := key.Key()
	keys := c.lastUpdatedKeys[hash]
	for i := range keys {
		if keys[i].key.Equals(key) {
			keys[i].updatedAt = updatedAt
			keys[i].key = key
			c.lastUpdatedKeys[hash] = keys
			return
		}
	}
	c.lastUpdatedKeys[hash] = append(keys, keyContainer[K]{
		key:       key,
		updatedAt: updatedAt,
	})
}

// SetQuietly is an optimized method that adds value to the cache for the provided key but does so without
// altering the change history. This operation can be used when modifications should not trigger cache change diff.
// This operation is much faster and can be used to optimize cache performance in case you don't want to track changes.
func (c *InMemoryHashMapCache[K, T]) SetQuietly(key K, value T) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.addTran(key, value)
	n := time.Now()
	c.setLastUpdatedKey(key, n)
	c.lastUpdated = n
}

// Get retrieves the value associated with the provided key from the cache.
// The operation is thread-safe and does not alter the change history.
func (c *InMemoryHashMapCache[K, T]) Get(key K) (*T, bool) {
	value, ok := c.GetValue(key)
	if !ok {
		return nil, false
	}
	return &value, true
}

func (c *InMemoryHashMapCache[K, T]) GetValue(key K) (T, bool) {
	c.vMtx.RLock()
	if c.ttl == nil {
		defer c.vMtx.RUnlock()
		return c.getUnsafe(key)
	}
	c.vMtx.RUnlock()

	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	if c.outdatedKeyUnsafe(key) {
		c.dropKey(key)
		c.removeChangedKey(key)
		c.removeLastUpdatedKey(key)
		c.compactIfEmpty()
		var zero T
		return zero, false
	}

	return c.getUnsafe(key)
}

func (c *InMemoryHashMapCache[K, T]) getUnsafe(key K) (T, bool) {
	values, ok := c.values[key.Key()]
	if !ok {
		var zero T
		return zero, false
	}

	for i := range values {
		if values[i].key.Equals(key) {
			return values[i].value, true
		}
	}

	var zero T
	return zero, false
}

func (c *InMemoryHashMapCache[K, T]) outdatedKeyUnsafe(key K) bool {
	if c.ttl == nil {
		return false
	}
	for _, lu := range c.lastUpdatedKeys[key.Key()] {
		if lu.key.Equals(key) {
			return time.Since(lu.updatedAt) > *c.ttl
		}
	}

	return true
}

// Changes returns a slice of keys that have been modified in the cache.
// This method provides a way to track changes made to the cache, useful for scenarios like cache syncing.
func (c *InMemoryHashMapCache[K, T]) Changes() []K {
	c.vMtx.RLock()
	defer c.vMtx.RUnlock()

	result := make([]K, 0, len(c.changes))
	for _, keys := range c.changes {
		result = append(result, keys...)
	}

	return result
}

func (c *InMemoryHashMapCache[K, T]) Keys() []K {
	c.vMtx.RLock()
	defer c.vMtx.RUnlock()

	result := make([]K, 0, len(c.values))
	for _, values := range c.values {
		for i := range values {
			result = append(result, values[i].key)
		}
	}

	return result
}

// Drop completely clears the cache, removing all entries. The operation is thread-safe.
func (c *InMemoryHashMapCache[K, T]) Drop() {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.dropAll()
	c.changes = make(map[int64][]K)
	c.lastUpdatedKeys = make(map[int64][]keyContainer[K])
}

// DropKey removes the value associated with the provided key from the cache. The operation is thread-safe.
func (c *InMemoryHashMapCache[K, T]) DropKey(key K) {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()
	c.dropKey(key)
	c.removeChangedKey(key)
	c.removeLastUpdatedKey(key)
	c.compactIfEmpty()
}

// Outdated checks if the provided key or the entire cache (if no key is provided)
// is outdated based on the set TTL. Returns true if outdated, false otherwise.
func (c *InMemoryHashMapCache[K, T]) Outdated(key uopt.Opt[K]) bool {
	c.vMtx.RLock()
	defer c.vMtx.RUnlock()

	if c.ttl == nil {
		return false
	}

	if key.Present() {
		k := key.Get()
		return c.outdatedKeyUnsafe(*k)
	}

	return false
}

func (c *InMemoryHashMapCache[K, T]) RemoveOutdated() int {
	c.vMtx.Lock()
	defer c.vMtx.Unlock()

	if c.ttl == nil {
		return 0
	}

	var expired []K
	for _, keys := range c.lastUpdatedKeys {
		for _, lu := range keys {
			if time.Since(lu.updatedAt) > *c.ttl {
				expired = append(expired, lu.key)
			}
		}
	}
	for _, key := range expired {
		c.dropKey(key)
		c.removeChangedKey(key)
		c.removeLastUpdatedKey(key)
	}
	c.compactIfEmpty()

	return len(expired)
}

func (c *InMemoryHashMapCache[K, T]) dropAll() {
	c.values = make(map[int64][]hashValueContainer[K, T])
}

func (c *InMemoryHashMapCache[K, T]) compactIfEmpty() {
	if len(c.values) != 0 {
		return
	}
	c.values = make(map[int64][]hashValueContainer[K, T])
	c.changes = make(map[int64][]K)
	c.lastUpdatedKeys = make(map[int64][]keyContainer[K])
}

func (c *InMemoryHashMapCache[K, T]) put(key K, value T) {
	hash := c.addTran(key, value)
	c.addChangedKey(hash, key)
}

func (c *InMemoryHashMapCache[K, T]) addChangedKey(hash int64, key K) {
	keys := c.changes[hash]
	for _, changed := range keys {
		if changed.Equals(key) {
			return
		}
	}
	c.changes[hash] = append(keys, key)
}

func (c *InMemoryHashMapCache[K, T]) removeChangedKey(key K) {
	hash := key.Key()
	keys := c.changes[hash]
	for i := range keys {
		if keys[i].Equals(key) {
			keys = slices.Delete(keys, i, i+1)
			break
		}
	}
	if len(keys) == 0 {
		delete(c.changes, hash)
		return
	}
	c.changes[hash] = keys
}

func (c *InMemoryHashMapCache[K, T]) removeLastUpdatedKey(key K) {
	hash := key.Key()
	keys := c.lastUpdatedKeys[hash]
	for i := range keys {
		if keys[i].key.Equals(key) {
			keys = slices.Delete(keys, i, i+1)
			break
		}
	}
	if len(keys) == 0 {
		delete(c.lastUpdatedKeys, hash)
		return
	}
	c.lastUpdatedKeys[hash] = keys
}

func (c *InMemoryHashMapCache[K, T]) addTran(key K, value T) int64 {
	keyHash := key.Key()
	values := c.values[keyHash]
	if len(values) == 0 {
		values = make([]hashValueContainer[K, T], 0)
		values = append(values, hashValueContainer[K, T]{
			key:   key,
			value: value,
		})
		c.values[keyHash] = values
	} else {
		for i, v := range values {
			if v.key.Equals(key) {
				values[i] = hashValueContainer[K, T]{
					key:   key,
					value: value,
				}
				c.values[keyHash] = values
				return keyHash
			}
		}
		values = append(values, hashValueContainer[K, T]{
			key:   key,
			value: value,
		})
		c.values[keyHash] = values
	}

	return keyHash
}

func (c *InMemoryHashMapCache[K, T]) dropKey(key K) {
	hash := key.Key()
	values := c.values[hash]
	for i := range values {
		if values[i].key.Equals(key) {
			values = slices.Delete(values, i, i+1)
			break
		}
	}
	if len(values) == 0 {
		delete(c.values, hash)
		return
	}
	c.values[hash] = values
}

// InMemoryComparableMapCache provides an in-memory caching mechanism for single-value entries.
// It supports optional TTL for entries and ensures concurrency-safe operations.
// It is very similiar to InMemoryHashMapCache by behaviour, and the only difference is a key type constraint.
type InMemoryComparableMapCache[K comparable, T any] struct {
	values   sync.Map
	changes  sync.Map
	ttlNanos atomic.Int64

	// entryMtx coordinates expiration and writes. Readers load value and TTL together.
	entryMtx sync.RWMutex
	// bufferedKeys holds a reservation for each admitted key. A nonzero sequence
	// identifies its latest queued write, and zero identifies a committed key.
	bufferedKeys map[K]bufferedComparableMapReservation

	bufferClosed    bool
	bufferQueue     chan bufferedComparableMapEntry[K, T]
	bufferQueueSize int
	bufferWorkers   int
	bufferedMaxKeys int64
	bufferedSeq     uint64
	bufferWG        sync.WaitGroup
	bufferWorkersWG sync.WaitGroup
	bufferAddMtx    sync.Mutex
}

type comparableMapCacheValue[T any] struct {
	value     T
	expiresAt time.Time
}

func (entry comparableMapCacheValue[T]) expired() bool {
	return !entry.expiresAt.IsZero() && time.Now().After(entry.expiresAt)
}

func (entry comparableMapCacheValue[T]) storedValue() any {
	if entry.expiresAt.IsZero() {
		return entry.value
	}
	return entry
}

func readComparableMapCacheValue[T any](raw any) comparableMapCacheValue[T] {
	if entry, ok := raw.(comparableMapCacheValue[T]); ok {
		return entry
	}
	value, _ := raw.(T)
	return comparableMapCacheValue[T]{value: value}
}

const (
	defaultComparableMapCacheBufferedWorkers   = 4
	defaultComparableMapCacheBufferedQueueSize = 65536
)

type InMemoryComparableMapCacheOptions struct {
	// TTL configures cache entry time-to-live.
	TTL uopt.Opt[time.Duration]
	// BufferedWorkers configures how many workers apply buffered writes.
	BufferedWorkers int
	// BufferedQueueSize configures the buffered write queue capacity.
	BufferedQueueSize int
	// BufferedMaxKeys limits keys accepted through buffered writes. Zero means unlimited.
	// Synchronous Set and SetQuietly keep exact write semantics and are not rejected by this limit.
	BufferedMaxKeys int64
}

type bufferedComparableMapEntry[K comparable, T any] struct {
	key   K
	value T
	seq   uint64
}

type bufferedComparableMapReservation struct {
	seq          uint64
	trackChanges bool
}

// NewInMemoryComparableMapCache creates a new instance of InMemoryComparableMapCache.
// It accepts an optional TTL (time-to-live) duration for cache entries.
func NewInMemoryComparableMapCache[K comparable, T any](ttl uopt.Opt[time.Duration]) *InMemoryComparableMapCache[K, T] {
	return NewInMemoryComparableMapCacheWithOptions[K, T](InMemoryComparableMapCacheOptions{
		TTL: ttl,
	})
}

// NewInMemoryComparableMapCacheWithOptions creates a new InMemoryComparableMapCache with TTL and buffered write options.
func NewInMemoryComparableMapCacheWithOptions[K comparable, T any](
	options InMemoryComparableMapCacheOptions,
) *InMemoryComparableMapCache[K, T] {
	c := &InMemoryComparableMapCache[K, T]{
		bufferQueueSize: normalizeComparableMapCacheBufferedQueueSize(options.BufferedQueueSize),
		bufferWorkers:   normalizeComparableMapCacheBufferedWorkers(options.BufferedWorkers),
		bufferedMaxKeys: normalizeComparableMapCacheBufferedMaxKeys(options.BufferedMaxKeys),
	}
	c.SetTTL(options.TTL)
	return c
}

func normalizeComparableMapCacheBufferedWorkers(workers int) int {
	if workers > 0 {
		return workers
	}

	return defaultComparableMapCacheBufferedWorkers
}

func normalizeComparableMapCacheBufferedQueueSize(queueSize int) int {
	if queueSize > 0 {
		return queueSize
	}

	return defaultComparableMapCacheBufferedQueueSize
}

func normalizeComparableMapCacheBufferedMaxKeys(maxKeys int64) int64 {
	if maxKeys > 0 {
		return maxKeys
	}

	return 0
}

func (c *InMemoryComparableMapCache[K, T]) SetTTL(ttl uopt.Opt[time.Duration]) {
	c.entryMtx.Lock()
	defer c.entryMtx.Unlock()

	t := max(ttl.OrElse(0), 0)
	if t == 0 && c.ttlNanos.Load() == 0 {
		return
	}
	var expiresAt time.Time
	if t > 0 {
		expiresAt = time.Now().Add(t)
	}
	c.values.Range(func(key, raw any) bool {
		entry := readComparableMapCacheValue[T](raw)
		entry.expiresAt = expiresAt
		c.values.Store(key, entry.storedValue())
		return true
	})
	c.ttlNanos.Store(int64(t))
}

func (c *InMemoryComparableMapCache[K, T]) ttl() time.Duration {
	nanos := c.ttlNanos.Load()
	if nanos <= 0 {
		return 0
	}

	return time.Duration(nanos)
}

func rangeSyncMapKeys[K comparable](m *sync.Map) []K {
	result := make([]K, 0)
	m.Range(func(key, _ any) bool {
		// A nil interface is a valid map key but does not pass a type assertion.
		typedKey, _ := key.(K)
		result = append(result, typedKey)
		return true
	})

	return result
}

// Set updates the cache value for the provided key. If the key already exists,
// its previous value is replaced with the new value. The operation is thread-safe.
func (c *InMemoryComparableMapCache[K, T]) Set(key K, value T) {
	if key != key {
		return
	}
	c.entryMtx.RLock()
	c.storeValue(key, value, true)
	c.entryMtx.RUnlock()
}

func (c *InMemoryComparableMapCache[K, T]) setBuffered(key K, value T) bool {
	return c.enqueueBuffered(key, value, true)
}

// SetQuietly adds a value to the cache for the provided key without altering the change history.
// This method is thread-safe and optimized for performance when change tracking is unnecessary.
func (c *InMemoryComparableMapCache[K, T]) SetQuietly(key K, value T) {
	if key != key {
		return
	}
	c.entryMtx.RLock()
	c.storeValue(key, value, false)
	c.entryMtx.RUnlock()
}

func (c *InMemoryComparableMapCache[K, T]) storeValue(key K, value T, trackChanges bool) {
	entry := comparableMapCacheValue[T]{value: value}
	if ttl := c.ttl(); ttl > 0 {
		entry.expiresAt = time.Now().Add(ttl)
	}
	c.values.Store(key, entry.storedValue())
	if trackChanges {
		c.changes.Store(key, struct{}{})
	}
}

func (c *InMemoryComparableMapCache[K, T]) setQuietlyBuffered(key K, value T) bool {
	return c.enqueueBuffered(key, value, false)
}

func (c *InMemoryComparableMapCache[K, T]) enqueueBuffered(key K, value T, trackChanges bool) bool {
	// A non-reflexive key cannot be looked up, expired or released by a worker.
	if key != key {
		return false
	}
	c.bufferAddMtx.Lock()
	defer c.bufferAddMtx.Unlock()

	if c.bufferClosed {
		return false
	}

	c.entryMtx.Lock()
	pending, reserved := c.bufferedKeys[key]
	if !reserved && c.bufferedMaxKeys > 0 && int64(len(c.bufferedKeys)) >= c.bufferedMaxKeys {
		c.entryMtx.Unlock()
		return false
	}
	if c.bufferedKeys == nil {
		c.bufferedKeys = make(map[K]bufferedComparableMapReservation)
	}
	c.bufferedSeq++
	seq := c.bufferedSeq
	c.bufferedKeys[key] = bufferedComparableMapReservation{
		seq:          seq,
		trackChanges: pending.trackChanges || trackChanges,
	}
	// A full queue needs workers to make progress while the producer waits.
	c.entryMtx.Unlock()

	if c.bufferQueue == nil {
		c.startBuffer()
	}

	c.bufferWG.Add(1)
	c.bufferQueue <- bufferedComparableMapEntry[K, T]{
		key:   key,
		value: value,
		seq:   seq,
	}

	return true
}

func (c *InMemoryComparableMapCache[K, T]) startBuffer() {
	c.bufferQueueSize = normalizeComparableMapCacheBufferedQueueSize(c.bufferQueueSize)
	c.bufferWorkers = normalizeComparableMapCacheBufferedWorkers(c.bufferWorkers)
	c.bufferQueue = make(chan bufferedComparableMapEntry[K, T], c.bufferQueueSize)

	for i := 0; i < c.bufferWorkers; i++ {
		c.bufferWorkersWG.Add(1)
		go c.bufferWorker(c.bufferQueue)
	}
}

func (c *InMemoryComparableMapCache[K, T]) bufferWorker(queue <-chan bufferedComparableMapEntry[K, T]) {
	defer c.bufferWorkersWG.Done()

	for entry := range queue {
		c.entryMtx.Lock()
		if reservation, ok := c.bufferedKeys[entry.key]; ok && reservation.seq == entry.seq {
			c.storeValue(entry.key, entry.value, reservation.trackChanges)
			if c.bufferedMaxKeys > 0 {
				c.bufferedKeys[entry.key] = bufferedComparableMapReservation{}
			} else {
				delete(c.bufferedKeys, entry.key)
			}
		}
		c.entryMtx.Unlock()
		c.bufferWG.Done()
	}
}

func (c *InMemoryComparableMapCache[K, T]) waitBuffered() {
	c.bufferAddMtx.Lock()
	c.bufferWG.Wait()
	c.bufferAddMtx.Unlock()
}

func (c *InMemoryComparableMapCache[K, T]) closeBuffered() {
	c.bufferAddMtx.Lock()
	defer c.bufferAddMtx.Unlock()

	c.bufferClosed = true
	if c.bufferQueue != nil {
		c.bufferWG.Wait()
		close(c.bufferQueue)
		c.bufferWorkersWG.Wait()
		c.bufferQueue = nil
		c.entryMtx.Lock()
		c.bufferedKeys = nil
		c.entryMtx.Unlock()
	}
}

// Get retrieves the value associated with the provided key from the cache.
// It returns a pointer to the value and a boolean indicating whether the key was found.
// The operation is thread-safe.
func (c *InMemoryComparableMapCache[K, T]) Get(key K) (*T, bool) {
	value, ok := c.GetValue(key)
	if !ok {
		return nil, false
	}
	return &value, true
}

func (c *InMemoryComparableMapCache[K, T]) GetValue(key K) (T, bool) {
	entry, ok := c.loadValue(key)
	if ok && entry.expired() {
		c.entryMtx.Lock()
		entry, ok = c.loadValue(key)
		if ok && entry.expired() {
			c.deleteExpiredValue(key)
			entry, ok = comparableMapCacheValue[T]{}, false
		}
		c.entryMtx.Unlock()
	}
	return entry.value, ok && any(entry.value) != nil
}

func (c *InMemoryComparableMapCache[K, T]) loadValue(key K) (comparableMapCacheValue[T], bool) {
	raw, ok := c.values.Load(key)
	return readComparableMapCacheValue[T](raw), ok
}

// Changes returns a slice of keys that have been modified in the cache since the last call to Changes.
// This method is thread-safe.
func (c *InMemoryComparableMapCache[K, T]) Changes() []K {
	c.entryMtx.Lock()
	defer c.entryMtx.Unlock()
	return rangeSyncMapKeys[K](&c.changes)
}

func (c *InMemoryComparableMapCache[K, T]) Keys() []K {
	c.entryMtx.Lock()
	defer c.entryMtx.Unlock()
	return rangeSyncMapKeys[K](&c.values)
}

// Drop completely clears the cache, removing all entries. The operation is thread-safe.
func (c *InMemoryComparableMapCache[K, T]) Drop() {
	c.bufferAddMtx.Lock()
	defer c.bufferAddMtx.Unlock()
	c.bufferWG.Wait()

	c.entryMtx.Lock()
	defer c.entryMtx.Unlock()
	c.values.Clear()
	c.changes.Clear()
	c.bufferedKeys = nil
}

// DropKey removes the value associated with the provided key from the cache.
// The operation is thread-safe.
func (c *InMemoryComparableMapCache[K, T]) DropKey(key K) {
	c.bufferAddMtx.Lock()
	defer c.bufferAddMtx.Unlock()
	c.bufferWG.Wait()

	c.entryMtx.Lock()
	defer c.entryMtx.Unlock()
	c.values.Delete(key)
	c.changes.Delete(key)
	delete(c.bufferedKeys, key)
}

func (c *InMemoryComparableMapCache[K, T]) deleteExpiredValue(key K) {
	c.values.Delete(key)
	c.changes.Delete(key)
	if c.bufferedKeys[key].seq == 0 {
		delete(c.bufferedKeys, key)
	}
}

// Outdated checks if the provided key is outdated based on the set TTL (time-to-live).
// Returns true if outdated, false otherwise.
// If no TTL is set, it returns false. If TTL is set and the key does not exist, it returns true.
func (c *InMemoryComparableMapCache[K, T]) Outdated(key uopt.Opt[K]) bool {
	if k := key.Get(); k != nil {
		entry, ok := c.loadValue(*k)
		if ok {
			return entry.expired()
		}
		return c.ttlNanos.Load() > 0
	}

	return false
}

func (c *InMemoryComparableMapCache[K, T]) RemoveOutdated() int {
	if c.ttlNanos.Load() <= 0 {
		return 0
	}

	removed := 0
	c.values.Range(func(rawKey, rawValue any) bool {
		if !readComparableMapCacheValue[T](rawValue).expired() {
			return true
		}
		key, _ := rawKey.(K)
		c.entryMtx.Lock()
		entry, ok := c.loadValue(key)
		if ok && entry.expired() {
			c.deleteExpiredValue(key)
			removed++
		}
		c.entryMtx.Unlock()
		return true
	})

	return removed
}

// InMemoryBufferedComparableMapCache wraps InMemoryComparableMapCache and uses buffered writes by default.
// Set and SetQuietly enqueue writes and return immediately. Call Wait to make accepted writes visible deterministically.
// If BufferedMaxKeys is configured, new keys above the limit can be rejected silently by Set and SetQuietly.
type InMemoryBufferedComparableMapCache[K comparable, T any] struct {
	cache *InMemoryComparableMapCache[K, T]
}

// NewInMemoryBufferedComparableMapCache creates a buffered comparable-key cache with default buffered write settings.
func NewInMemoryBufferedComparableMapCache[K comparable, T any](
	ttl uopt.Opt[time.Duration],
) *InMemoryBufferedComparableMapCache[K, T] {
	return NewInMemoryBufferedComparableMapCacheWithOptions[K, T](InMemoryComparableMapCacheOptions{
		TTL: ttl,
	})
}

// NewInMemoryBufferedComparableMapCacheWithOptions creates a buffered comparable-key cache with custom settings.
func NewInMemoryBufferedComparableMapCacheWithOptions[K comparable, T any](
	options InMemoryComparableMapCacheOptions,
) *InMemoryBufferedComparableMapCache[K, T] {
	return &InMemoryBufferedComparableMapCache[K, T]{
		cache: NewInMemoryComparableMapCacheWithOptions[K, T](options),
	}
}

func (c *InMemoryBufferedComparableMapCache[K, T]) SetTTL(ttl uopt.Opt[time.Duration]) {
	c.cache.SetTTL(ttl)
}

func (c *InMemoryBufferedComparableMapCache[K, T]) Set(key K, value T) {
	c.cache.setBuffered(key, value)
}

func (c *InMemoryBufferedComparableMapCache[K, T]) SetQuietly(key K, value T) {
	c.cache.setQuietlyBuffered(key, value)
}

// Wait blocks until all currently accepted buffered updates are applied.
func (c *InMemoryBufferedComparableMapCache[K, T]) Wait() {
	c.cache.waitBuffered()
}

// CloseBuffered waits for buffered updates and stops background buffer workers.
// After CloseBuffered, Set and SetQuietly stop accepting buffered writes.
func (c *InMemoryBufferedComparableMapCache[K, T]) CloseBuffered() {
	c.cache.closeBuffered()
}

func (c *InMemoryBufferedComparableMapCache[K, T]) Get(key K) (*T, bool) {
	return c.cache.Get(key)
}

func (c *InMemoryBufferedComparableMapCache[K, T]) GetValue(key K) (T, bool) {
	return c.cache.GetValue(key)
}

func (c *InMemoryBufferedComparableMapCache[K, T]) Changes() []K {
	return c.cache.Changes()
}

func (c *InMemoryBufferedComparableMapCache[K, T]) Keys() []K {
	return c.cache.Keys()
}

func (c *InMemoryBufferedComparableMapCache[K, T]) Drop() {
	c.cache.Drop()
}

func (c *InMemoryBufferedComparableMapCache[K, T]) DropKey(key K) {
	c.cache.DropKey(key)
}

func (c *InMemoryBufferedComparableMapCache[K, T]) Outdated(key uopt.Opt[K]) bool {
	return c.cache.Outdated(key)
}

func (c *InMemoryBufferedComparableMapCache[K, T]) RemoveOutdated() int {
	return c.cache.RemoveOutdated()
}
