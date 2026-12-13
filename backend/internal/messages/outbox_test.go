package messages

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestComputeOutboxDelay(t *testing.T) {
	assert.Equal(t, OutboxDebounceDelay, computeOutboxDelay(1, 0))
	assert.Equal(t, OutboxDebounceDelay, computeOutboxDelay(24, 0))
	assert.Equal(t, time.Duration(0), computeOutboxDelay(25, 0))
	assert.Equal(t, time.Duration(0), computeOutboxDelay(50, 20))
	assert.Equal(t, OutboxDebounceDelay, computeOutboxDelay(44, 20))
}
