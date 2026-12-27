package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/LeonBerner/tsune/internal/jobclient"
)

// connectionNotes says once that the connection is lost, and once that it is back.
type connectionNotes struct {
	says func(string)
	lost bool
}

func (n *connectionNotes) loses(why error) {
	if !n.lost {
		n.lost = true
		n.says("lost the connection, so the command tries again: " + lineOf(why.Error()))
	}
}

func (n *connectionNotes) answers(connected bool) {
	if n.lost && connected {
		n.lost = false
		n.says("connected again")
	}
}

type heard struct {
	connection         jobclient.Connection
	readAgain, changed bool
	end                error
}

// follow reads now and after each change, until read says that it is done. The first read must work.
func follow[Update any](ctx context.Context, options *commandOptions, says func(string), open func(context.Context) *jobclient.Watch[Update], hears func(Update) heard, read func(context.Context) (done bool, err error)) error {
	watching, leave := context.WithCancel(ctx)
	defer leave()
	release := context.AfterFunc(ctx, func() { endWritesAfter(options.stderr, time.Second) })
	defer release()
	pace, notes := newReadPace(), &connectionNotes{says: says}
	defer pace.due.Stop()

	pace.starts()
	if done, err := read(ctx); done || err != nil {
		return err
	}
	pace.ends(true)

	updates, watch := make(chan heard), open(watching)
	go func() {
		for {
			update, end := watch.Next()
			if end != nil {
				send(watching, updates, heard{end: end})
				return
			}
			send(watching, updates, hears(update))
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case update := <-updates:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if update.end != nil {
				return update.end
			}
			pace.hears(update.connection, update.readAgain, update.changed)
			if update.connection.Why != nil {
				notes.loses(update.connection.Why)
			}
			if !pace.isLate(update.connection) {
				continue
			}
		case <-pace.due.C:
		}
		pace.starts()
		done, err := read(ctx)
		pace.ends(err == nil)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err == nil && done:
			return nil
		case err == nil:
			notes.answers(pace.connected)
		case isOwnFailure(err) || endsWatch(err, true):
			return err
		default:
			notes.loses(err)
		}
	}
}

// isOwnFailure is for an answer that this program could not write, which no new read repairs.
func isOwnFailure(err error) bool {
	known, ok := errors.AsType[*failure](err)
	return ok && known.kind == failed && !known.fromServer
}

// anotherDatabase explains why a server refuses a seq that it gave before.
func anotherDatabase(id string, err error) error {
	known, ok := errors.AsType[*failure](err)
	if !ok || known.kind != usage || !known.fromServer {
		return err
	}
	return &failure{kind: failed, fromServer: true, err: fmt.Errorf("the control plane does not have the last change of %s that this command saw. It possibly uses another database now, such as an older copy: %w", id, err)}
}
