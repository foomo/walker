package reports

import (
	"cmp"
	"slices"
	"time"
)

type score struct {
	TargetURL string
	Code      int
	Duration  time.Duration
}

func reportHighscore(p printer, s selection) {
	p.header("high score")
	scores := make([]score, 0, len(s.results))
	for _, r := range s.results {
		scores = append(scores, score{
			Duration:  r.Duration,
			Code:      r.Code,
			TargetURL: r.TargetURL,
		})
	}
	slices.SortFunc(scores, func(a, b score) int { return cmp.Compare(a.Duration, b.Duration) })
	for i, s := range scores {
		p.line(i, s.Code, s.TargetURL, s.Duration)
	}
}
