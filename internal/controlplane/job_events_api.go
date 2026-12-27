package controlplane

import (
	"context"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/apicall"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

const maxJobEvents = 200

func (a jobAPI) ListJobEvents(ctx context.Context, request *connect.Request[tsunev1.ListJobEventsRequest]) (*connect.Response[tsunev1.ListJobEventsResponse], error) {
	id, after, limit := request.Msg.JobId, request.Msg.AfterSeq, int(request.Msg.Limit)
	if limit < 0 || limit > maxJobEvents {
		return nil, apicall.Invalid("limit must be from 1 to %d, or 0 for the default", maxJobEvents)
	}
	if limit == 0 {
		limit = maxJobEvents
	}
	if after < 0 {
		return nil, apicall.Invalid("after_seq must not be negative")
	}
	if _, err := a.callers.ReadableJob(ctx, id); err != nil {
		return nil, err
	}
	records, err := a.store.EventsAfter(ctx, id, after, limit+1)
	if err != nil {
		return nil, apicall.Error(err)
	}
	if len(records) == 0 {
		last, err := a.store.LastEventSeq(ctx, id)
		switch {
		case err != nil:
			return nil, apicall.Error(err)
		case last == 0:
			// Each job has an event, so somebody deleted this one after the check above.
			return nil, apicall.LookupError("job", id, record.ErrNotFound)
		case after > last:
			return nil, apicall.Invalid("after_seq %d is not in the log of job %q, which ends at %d", after, id, last)
		}
	}
	response := &tsunev1.ListJobEventsResponse{NextSeq: after, HasMore: len(records) > limit}
	for _, record := range records[:min(len(records), limit)] {
		response.Events = append(response.Events, jobEvent(record))
		response.NextSeq = record.Seq
	}
	return connect.NewResponse(response), nil
}
