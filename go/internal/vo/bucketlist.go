package vo

import (
	"slices"
	"time"
)

type Bucket struct {
	Name string
	From time.Duration
	To   time.Duration
}

type BucketList []Bucket

// Index returns the bucket for d with [From, To) semantics - anything beyond
// the last bucket is counted in the last one
func (l BucketList) Index(d time.Duration) int {
	for i, bucket := range l {
		if d >= bucket.From && d < bucket.To {
			return i
		}
	}
	return len(l) - 1
}

var bucketList = BucketList{
	{"awesome", 0, 50 * time.Millisecond},
	{"great", 50 * time.Millisecond, 100 * time.Millisecond},
	{"ok, google loves you", 100 * time.Millisecond, 200 * time.Millisecond},
	{"not too good, but still ok", 200 * time.Millisecond, 300 * time.Millisecond},
	{"not great", 300 * time.Millisecond, 500 * time.Millisecond},
	{"bad, users start to feel a real difference", 500 * time.Millisecond, time.Second},
	{"really bad, you are loosing users", time.Second, 3 * time.Second},
	{"ouch this seems broken", 3 * time.Second, 5 * time.Second},
	{"catastrophic you site seems to be down", 5 * time.Second, 10 * time.Second},
	{"end of the world - this must not happen", 10 * time.Second, time.Hour},
}

func GetBucketList() BucketList {
	return slices.Clone(bucketList)
}
