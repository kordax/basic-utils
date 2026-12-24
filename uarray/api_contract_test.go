package uarray_test

import (
	"strconv"
	"testing"

	"github.com/kordax/basic-utils/v4/uarray"
	"github.com/stretchr/testify/assert"
)

func TestConcatMap(t *testing.T) {
	var visited []int
	result := uarray.ConcatMap([]int{1, 2, 3, 4}, func(value int) []string {
		visited = append(visited, value)
		if value == 2 {
			return nil
		}
		if value == 3 {
			return []string{}
		}
		return []string{strconv.Itoa(value), "next"}
	})
	assert.Equal(t, []int{1, 2, 3, 4}, visited)
	assert.Equal(t, []string{"1", "next", "4", "next"}, result)

	empty := uarray.ConcatMap([]int(nil), func(int) []string {
		t.Fatal("mapper must not run for empty input")
		return nil
	})
	assert.Empty(t, empty)
}

func TestFlatMapCompatibility(t *testing.T) {
	mapNested := uarray.FlatMap[int, string]
	values := [][]int{nil, {1}, {}, {2}}
	assert.Equal(t, []string{"1", "2"}, mapNested(values, strconv.Itoa))
	assert.Equal(t, mapNested(values, strconv.Itoa), uarray.FlattenMap(values, strconv.Itoa))
}

func TestRangeWithStepCompatibility(t *testing.T) {
	assert.Equal(t, []int{5}, uarray.RangeWithStep(5, 5, 2))
	assert.Equal(t, []int{-3, -1, 1, 3, 5}, uarray.RangeWithStep(-3, 4, 2))
}

func TestRangeWithStepExclusiveRejectsNonPositiveStep(t *testing.T) {
	assert.Panics(t, func() { uarray.RangeWithStepExclusive(1, 5, 0) })
	assert.Panics(t, func() { uarray.RangeWithStepExclusive(1, 5, -1) })
}

func TestRangeWithStepExclusiveBoundaries(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	minInt := -maxInt - 1
	for _, tc := range []struct {
		name           string
		from, to, step int
		want           []int
	}{
		{"exclusive aligned", 0, 6, 2, []int{0, 2, 4}},
		{"exclusive unaligned", 0, 5, 2, []int{0, 2, 4}},
		{"equal", 5, 5, 2, []int{}},
		{"descending bounds", 5, 0, 2, []int{}},
		{"cross zero", -3, 4, 2, []int{-3, -1, 1, 3}},
		{"near max", maxInt - 1, maxInt, 2, []int{maxInt - 1}},
		{"wide distance", minInt, maxInt, maxInt, []int{minInt, -1, maxInt - 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, uarray.RangeWithStepExclusive(tc.from, tc.to, tc.step))
		})
	}
	assert.Panics(t, func() { uarray.RangeWithStepExclusive(minInt, maxInt, 1) })
}
