package uset_test

import (
	"testing"

	"github.com/kordax/basic-utils/v4/uset"
	"github.com/stretchr/testify/assert"
)

func TestComparableHashSet_WithSize(t *testing.T) {
	t.Parallel()

	set := uset.NewComparableHashSetWithSize[testElement, int](10)
	assert.NotNil(t, set)
	assert.Equal(t, 0, set.Size())

	assert.True(t, set.Add(testElement{key: 1}))
	assert.Equal(t, 1, set.Size())
}

func TestComparableHashSet_Values(t *testing.T) {
	t.Parallel()

	set := uset.NewComparableHashSet[testElement, int](testElement{key: 1}, testElement{key: 2})
	values := set.Values()
	assert.Len(t, values, 2)
	assert.ElementsMatch(t, []testElement{{key: 1}, {key: 2}}, values)
}

func TestSynchronizedHashSet_NewFromSet(t *testing.T) {
	t.Parallel()

	base := uset.NewHashSet(1, 2, 3)
	s := uset.NewSynchronizedHashSetFromSet(base)

	assert.ElementsMatch(t, []int{1, 2, 3}, s.Values())
}

func TestSynchronizedHashSet_Values(t *testing.T) {
	t.Parallel()

	s := uset.NewSynchronizedHashSet[int]()
	s.Add(1)
	s.Add(2)

	assert.ElementsMatch(t, []int{1, 2}, s.Values())
}
