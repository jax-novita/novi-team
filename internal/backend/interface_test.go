package backend

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestStatus(t *testing.T) {
	failure := &Failure{Status: 429, Reason: "limited"}
	wrapped := fmt.Errorf("lookup: %w", failure)
	if !strings.Contains(wrapped.Error(), "limited") || Status(wrapped) != 429 || Status(errors.New("offline")) != 0 || Status(nil) != 0 {
		t.Fatal("failure classification")
	}
}
