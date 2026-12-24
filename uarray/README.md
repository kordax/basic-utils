# uarray

Slice utilities for searching, filtering, mapping, grouping, set-like operations, safe indexing, chunking, and string conversion.

Use this package when the standard `slices` package is too low-level for common collection workflows.

```go
values := []int{1, 2, 3, 4}
even := uarray.Filter(values, func(v int) bool { return v%2 == 0 })
sum := uarray.Reduce(values, 0, func(acc, v int) int { return acc + v })
```

## Mapping nested slices

`FlatMap` and `FlattenMap` flatten the input before applying the mapper.
`ConcatMap` applies the mapper to each input and joins the resulting slices in order.

```go
nested := [][]int{{1, 2}, {3}}
doubled := uarray.FlatMap(nested, func(n int) int { return n * 2 }) // [2 4 6]
pairs := uarray.ConcatMap([]int{1, 2}, func(n int) []int {
    return []int{n, -n}
}) // [1 -1 2 -2]
```

## Stepped ranges

For ascending ranges, `RangeWithStep` includes the first value that reaches or passes the upper bound.
Use `RangeWithStepExclusive` to stop before that bound. Both functions require a positive step.

```go
uarray.RangeWithStep(1, 10, 2)          // [1 3 5 7 9 11]
uarray.RangeWithStepExclusive(1, 10, 2) // [1 3 5 7 9]
```
