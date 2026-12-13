package ci

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func timedRun() Run {
	run := sampleRun()
	run.Started = time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	run.Duration = 12345 * time.Millisecond
	return run
}

func TestFormatsLeaveOutAnUnknownDuration(t *testing.T) {
	for name, format := range formats {
		var buf bytes.Buffer
		require.NoError(t, format(&buf, sampleRun()), string(name))
		assert.NotContains(t, buf.String(), "done in", name)
		assert.NotContains(t, buf.String(), "Time:", name)
		assert.NotContains(t, buf.String(), "durationMs", name)
		assert.NotContains(t, buf.String(), "timestamp=", name)
	}
}

func TestFormatTextSaysHowLongItTook(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, FormatText(&buf, timedRun()))
	assert.Contains(t, buf.String(), "Time:      12.3s\n")
}

func TestFormatJSONHasTheDuration(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, FormatJSON(&buf, timedRun()))
	var got struct {
		StartedAt  string
		DurationMs int64
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &got))
	assert.Equal(t, "2026-12-02T09:30:00Z", got.StartedAt)
	assert.EqualValues(t, 12345, got.DurationMs)
}

func TestFormatJUnitTimesOnlyTheFirstSuite(t *testing.T) {
	run := timedRun()
	run.Rules = []sitecheck.RuleInfo{{ID: "hsts", Type: "header"}}
	var buf bytes.Buffer
	require.NoError(t, FormatJUnit(&buf, run))
	assert.Contains(t, buf.String(), `time="12.345"`)
	assert.Contains(t, buf.String(), `timestamp="2026-12-02T09:30:00"`)
	assert.Equal(t, 1, bytes.Count(buf.Bytes(), []byte(`time="`)))
}
