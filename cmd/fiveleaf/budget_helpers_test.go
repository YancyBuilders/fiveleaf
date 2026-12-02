package main

import (
	"slices"
	"time"
)

// medianFrame returns the median of n runs of frame, after 3n to warm
// up. With builds, it counts the frames an input draws one by one.
func medianFrame(n int, frame func(), builds func() int) time.Duration {
	for range 3 * n {
		frame()
	}
	ds := make([]time.Duration, n)
	for i := range ds {
		start, was := time.Now(), 0
		if builds != nil {
			was = builds()
		}
		frame()
		ds[i] = time.Since(start)
		if builds != nil {
			ds[i] /= time.Duration(max(builds()-was, 1))
		}
	}
	slices.Sort(ds)
	return ds[n/2]
}
