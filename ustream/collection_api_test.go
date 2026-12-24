package ustream_test

import (
	"iter"
	"strconv"
	"testing"

	"github.com/kordax/basic-utils/v4/ustream"
	"github.com/stretchr/testify/assert"
)

func TestTerminalStreamTypedMaps(t *testing.T) {
	type entry struct {
		name  string
		score int
	}
	values := []entry{{"a", 1}, {"b", 2}, {"a", 3}}
	mapper := func(value entry) (string, string) { return value.name, strconv.Itoa(value.score) }
	stream := ustream.Of(values)
	terminal := stream.ToTerminal()

	assert.Equal(t, map[string]string{"a": "3", "b": "2"}, terminal.ToMap(mapper))
	assert.Equal(t, map[string][]string{"a": {"1", "3"}, "b": {"2"}}, terminal.ToMultiMap(mapper))
	assert.Equal(t, stream.ToMap(mapper), terminal.ToMap(mapper))
	assert.Equal(t, stream.ToMultiMap(mapper), terminal.ToMultiMap(mapper))
	assert.Equal(t, values, terminal.Collect())

	empty := ustream.Empty[entry]().ToTerminal()
	assert.Equal(t, map[string]string{}, empty.ToMap(mapper))
	assert.Equal(t, map[string][]string{}, empty.ToMultiMap(mapper))
}

func TestStreamingGroupedCollectors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		collect func(*ustream.Stream[int], func(int) string) any
		want    any
	}{
		{"group", func(s *ustream.Stream[int], key func(int) string) any { return s.GroupBy(key) }, map[string][]int{"0": {0, 2}, "1": {1, 3}}},
		{"count", func(s *ustream.Stream[int], key func(int) string) any { return s.CountBy(key) }, map[string]int{"0": 2, "1": 2}},
		{"index", func(s *ustream.Stream[int], key func(int) string) any { return s.IndexBy(key) }, map[string]int{"0": 2, "1": 3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keyCalls := 0
			traversals := 0
			source := ustream.FromSeq(func(yield func(int) bool) {
				traversals++
				for i := range 4 {
					assert.Equal(t, i, keyCalls, "each value must be processed before requesting the next")
					if !yield(i) {
						return
					}
				}
			})
			result := tc.collect(source, func(value int) string {
				keyCalls++
				return strconv.Itoa(value % 2)
			})
			assert.Equal(t, tc.want, result)
			assert.Equal(t, 1, traversals)
			assert.Equal(t, 4, keyCalls)
		})
	}

	empty := ustream.Empty[int]()
	key := func(int) string { t.Fatal("key must not run for empty input"); return "" }
	assert.Equal(t, map[string][]int{}, empty.GroupBy(key))
	assert.Equal(t, map[string]int{}, empty.CountBy(key))
	assert.Equal(t, map[string]int{}, empty.IndexBy(key))
}

func TestCollectSeqShortCircuit(t *testing.T) {
	produced := 0
	source := ustream.FromSeq(func(yield func(int) bool) {
		for value := 1; ; value++ {
			produced++
			if !yield(value) {
				return
			}
		}
	})
	first := source.CollectSeq(func(seq iter.Seq[int]) string {
		for value := range seq {
			return strconv.Itoa(value)
		}
		return "empty"
	})
	assert.Equal(t, "1", first)
	assert.Equal(t, 1, produced)

	var empty *ustream.Stream[int]
	assert.Zero(t, empty.CollectSeq(func(seq iter.Seq[int]) int {
		count := 0
		for range seq {
			count++
		}
		return count
	}))
}
