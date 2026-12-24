package ustr_test

import (
	"testing"

	"github.com/kordax/basic-utils/v4/ustr"
	"github.com/stretchr/testify/require"
)

func TestConcat(t *testing.T) {
	require.Equal(t, "abc", ustr.Concat("a", "b", "c"))
	require.Equal(t, "", ustr.Concat())
}
