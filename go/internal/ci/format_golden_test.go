package ci

import (
	"testing"
)

func TestOtherFormatsAreByteIdentical(t *testing.T) {
	runs := map[string]Run{
		"sample":   sampleRun(),
		"checks":   checksRun(),
		"passfail": passFailRun(),
		"timed":    timedRun(),
		"tags":     manyTagsRun(),
	}
	for _, format := range []string{"json", "junit", "github"} {
		for name, run := range runs {
			t.Run(format+"/"+name, func(t *testing.T) {
				golden(t, format+"-"+name+".golden", []byte(render(t, formats[Format(format)], run)))
			})
		}
	}
}
