package uopt_test

import (
	"math"
	"testing"
	"time"

	"github.com/kordax/basic-utils/v4/uopt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func requireScanRejected[T any](t *testing.T, initial T, src any) {
	t.Helper()
	opt := uopt.Of(initial)
	require.Error(t, opt.Scan(src))
	assert.Equal(t, initial, opt.Def(), "a failed scan must preserve the previous value")
}

func TestScanNumericConversionSafety(t *testing.T) {
	t.Run("narrow signed", func(t *testing.T) {
		requireScanRejected(t, int8(7), int64(300))
		requireScanRejected(t, int8(7), int64(-129))
		requireScanRejected(t, int8(7), float64(128))
	})
	t.Run("unsigned bounds", func(t *testing.T) {
		requireScanRejected(t, uint64(7), int64(-1))
		requireScanRejected(t, uint8(7), uint64(256))
		requireScanRejected(t, int64(7), uint64(math.MaxUint64))
	})
	t.Run("float to integer", func(t *testing.T) {
		for _, src := range []float64{1.5, math.NaN(), math.Inf(1), math.Inf(-1), 0x1p63} {
			requireScanRejected(t, int64(7), src)
		}
		for _, src := range []float64{-1, 1.5, math.NaN(), math.Inf(1), math.Inf(-1), 0x1p64} {
			requireScanRejected(t, uint64(7), src)
		}
	})
	t.Run("duration", func(t *testing.T) {
		for _, src := range []any{1.5, math.Inf(1), 0x1p63, uint64(math.MaxUint64)} {
			requireScanRejected(t, time.Second, src)
		}
		var opt uopt.Opt[time.Duration]
		for _, src := range []any{int64(2_000_000_000), float64(2_000_000_000), "2s"} {
			require.NoError(t, opt.Scan(src))
			assert.Equal(t, 2*time.Second, opt.Def())
		}
	})
	t.Run("float narrowing", func(t *testing.T) {
		requireScanRejected(t, float32(7), math.MaxFloat64)
	})
	t.Run("valid boundaries", func(t *testing.T) {
		var signed uopt.Opt[int8]
		for _, src := range []int64{-128, 0, 127} {
			require.NoError(t, signed.Scan(src))
			assert.EqualValues(t, src, signed.Def())
		}
		var unsigned uopt.Opt[uint8]
		require.NoError(t, unsigned.Scan(float64(255)))
		assert.Equal(t, uint8(255), unsigned.Def())
		var wide uopt.Opt[int64]
		require.NoError(t, wide.Scan(-0x1p63))
		assert.Equal(t, int64(math.MinInt64), wide.Def())
	})
}

func TestScanNamedScalars(t *testing.T) {
	type status string
	type small int8
	type enabled bool
	type ratio float32

	for _, tc := range []struct {
		src  any
		want status
	}{
		{int64(42), "42"},
		{[]byte("active"), "active"},
		{"ready", "ready"},
		{status("named"), "named"},
		{true, "true"},
	} {
		var opt uopt.Opt[status]
		require.NoError(t, opt.Scan(tc.src))
		assert.Equal(t, tc.want, opt.Def())
	}

	var number uopt.Opt[small]
	require.NoError(t, number.Scan(int64(42)))
	assert.Equal(t, small(42), number.Def())
	requireScanRejected(t, small(7), int64(300))
	var flag uopt.Opt[enabled]
	require.NoError(t, flag.Scan("true"))
	assert.Equal(t, enabled(true), flag.Def())
	var fraction uopt.Opt[ratio]
	require.NoError(t, fraction.Scan(1.25))
	assert.Equal(t, ratio(1.25), fraction.Def())
	requireScanRejected(t, ratio(7), math.MaxFloat64)
}
