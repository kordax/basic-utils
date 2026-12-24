package ustream_test

import (
	"testing"

	"github.com/kordax/basic-utils/v4/ustream"
	"github.com/stretchr/testify/assert"
)

func TestStreamToMultiMap(t *testing.T) {
	grouped := ustream.From("alpha", "atom", "beta").CollectWith(ustream.ToMultiMap(func(value string) (string, string) {
		return string(value[0]), value
	}))

	assert.Equal(t, map[string][]string{
		"a": {"alpha", "atom"},
		"b": {"beta"},
	}, grouped)
}

func TestStream_EmptySeq(t *testing.T) {
	stream := (*ustream.Stream[int])(nil)

	assert.Empty(t, stream.Collect())
	assert.Empty(t, ustream.Empty[int]().Collect())
	assert.Empty(t, ustream.From[int]().Collect())
	assert.Empty(t, ustream.Of[int](nil).Collect())
	assert.Empty(t, ustream.FromSeq[int](nil).Collect())
}
