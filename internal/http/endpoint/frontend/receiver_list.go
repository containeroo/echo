package frontend

import "github.com/containeroo/echo/internal/signal"

// receivers scopes notification state to the receiver being inspected.
func (req listRequest) receivers(v *receiversData) {
	v.Receivers = resourcePage(req, "receivers", v.Receivers, receiverSearchText, receiverOrder)
	if v.Detail == nil {
		return
	}

	v.LinkedSignals = resourcePage(req, "receiver-signals", v.LinkedSignals, linkedSignalSearchText, func(column string) listOrder[signal.Record] {
		if column == "notifications" {
			return textOrder(func(r *signal.Record) string { return assignmentState(r, v.Detail.ID) })
		}
		return signalOrder(column)
	})
}

// assignmentState reports whether this receiver is muted for one signal.
func assignmentState(r *signal.Record, id string) string {
	for _, badge := range r.ReceiverBadges {
		if badge.ID == id && badge.Disabled {
			return "Muted"
		}
	}
	return "Enabled"
}

// linkedSignalSearchText limits matching to fields shown on the receiver page.
func linkedSignalSearchText(r *signal.Record) string {
	return r.Title + " " + r.GroupName + " " + r.Status.Label()
}

// receiverSearchText omits endpoint settings and credentials.
func receiverSearchText(r *signal.ReceiverMetadata) string {
	search := r.Name + " " + r.Description + " " + string(r.Kind)
	if r.GroupID == "" {
		search += " Global"
	}
	return search
}

// receiverOrder sorts by public receiver metadata.
func receiverOrder(column string) listOrder[signal.ReceiverMetadata] {
	switch column {
	case "receiver":
		return textOrder(func(r *signal.ReceiverMetadata) string { return r.Name })
	case "type":
		return textOrder(func(r *signal.ReceiverMetadata) string { return string(r.Kind) })
	case "notify_on":
		return textOrder(notificationEvents)
	}
	return listOrder[signal.ReceiverMetadata]{}
}

// notificationEvents follows the event order in the receiver list.
func notificationEvents(r *signal.ReceiverMetadata) string {
	switch {
	case r.SkipMissing && r.SkipRestored:
		return ""
	case r.SkipMissing:
		return "Signal restored"
	case r.SkipRestored:
		return "Missing"
	default:
		return "Missing · Signal restored"
	}
}
