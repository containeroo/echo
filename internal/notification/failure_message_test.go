package notification

import (
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFailureMessageTemplate(t *testing.T) {
	t.Parallel()
	body, err := bodyTemplate(signal.ReceiverWebhook, `{"message":{{ .FailureMessage | json }},"reason":{{ .Reason | json }}}`)
	require.NoError(t, err)
	data := payload(signal.Receiver{}, signal.Event{Kind: signal.EventMissing, Reason: "Explicit failure report", FailureMessage: "Disk \"full\"\nRetry later"})
	rendered, err := body.Render(data.Data("Backup"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"message":"Disk \"full\"\nRetry later","reason":"Explicit failure report"}`, string(rendered))
}
