package instagram

import (
	"errors"
	"testing"

	"meta-hashtag-views/internal/igdomain"
)

func TestAnErrorAnswerIsReadForItsReasonWhateverItsStatus(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		reason igdomain.StopReason
	}{
		{"401 without a body", 401, ``, igdomain.StopLoginRequired},
		{"Meta error for the page tokens on a 400", 400, `for (;;);{"error":1357004,"errorSummary":"Sorry, something went wrong"}`, igdomain.StopLoginRequired},
		{"Meta error for the page tokens on a 403", 403, `for (;;);{"error":1357004}`, igdomain.StopLoginRequired},
		{"another Meta error on a 400", 400, `for (;;);{"error":1357001}`, igdomain.StopUnrecognizedResponse},
		{"challenge_required in capitals", 400, `{"message":"Challenge_Required","status":"fail"}`, igdomain.StopCheckpoint},
		{"CHECKPOINT_REQUIRED", 400, `{"message":"CHECKPOINT_REQUIRED","status":"fail"}`, igdomain.StopCheckpoint},
		{"Login_Required", 400, `{"message":"Login_Required","status":"fail"}`, igdomain.StopLoginRequired},
		{"Meta error for the page tokens on a 200", 200, `for (;;);{"error":1357004}`, igdomain.StopLoginRequired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := classify(EndpointSearch, tt.status, "", []byte(tt.body), parseSearchPage)
			blocked, ok := errors.AsType[*BlockedError](err)
			if !ok || blocked.Reason != tt.reason {
				t.Errorf("error = %v, want %s", err, tt.reason)
			}
		})
	}
}
