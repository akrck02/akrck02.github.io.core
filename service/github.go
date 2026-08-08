package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/go-github/v66/github"

	"github.com/akrck02/akrck02.github.io.core/database/dal"
	"github.com/akrck02/akrck02.github.io.core/model"
	"github.com/akrck02/akrck02.github.io.core/sdk/logger"
)

// ErrRateLimited wraps any GitHub rate-limit/abuse error so callers (the daemon)
// can recognise it and simply wait for the next tick.
var ErrRateLimited = errors.New("github rate limited")

// GitHub syncs live repo data (stars, pushed_at, archived) into the projects
// table and adds genuinely-new, non-excluded repos as software. Syncs are
// single-flight: overlapping triggers (ticker + webhook) never run concurrently.
type GitHub struct {
	db     *sql.DB
	client *github.Client
	user   string
	syncMu sync.Mutex
}

// NewGitHub builds the sync service. An empty token still works (public data),
// it just gets the lower unauthenticated rate limit.
func NewGitHub(db *sql.DB, token, user string) *GitHub {
	client := github.NewClient(nil)
	if token != "" {
		client = client.WithAuthToken(token)
	}
	return &GitHub{db: db, client: client, user: user}
}

// SyncResult summarises what a sync did.
type SyncResult struct {
	Updated int `json:"updated"`
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
}

// Sync walks every owned repo and reconciles it with the store, blocking until
// any in-flight sync finishes. Safe to call repeatedly; curation is preserved.
func (g *GitHub) Sync(ctx context.Context) (SyncResult, error) {
	g.syncMu.Lock()
	defer g.syncMu.Unlock()
	return g.runSync(ctx)
}

// TrySync runs a sync only if none is already in progress. The bool reports
// whether it ran (false = skipped because another sync held the lock).
func (g *GitHub) TrySync(ctx context.Context) (SyncResult, bool, error) {
	if !g.syncMu.TryLock() {
		return SyncResult{}, false, nil
	}
	defer g.syncMu.Unlock()
	res, err := g.runSync(ctx)
	return res, true, err
}

func (g *GitHub) runSync(ctx context.Context) (SyncResult, error) {
	var res SyncResult

	opts := &github.RepositoryListByUserOptions{
		Type:        "owner",
		ListOptions: github.ListOptions{PerPage: 100},
	}

	for {
		repos, resp, err := g.client.Repositories.ListByUser(ctx, g.user, opts)
		if err != nil {
			return res, classifyErr(err)
		}

		for _, repo := range repos {
			id := repo.GetName()
			if repo.GetFork() || isExcluded(id) {
				res.Skipped++
				continue
			}

			pushedAt := ""
			if t := repo.GetPushedAt(); !t.IsZero() {
				pushedAt = t.Format(time.RFC3339)
			}

			affected, err := dal.UpdateLiveFields(g.db, id, repo.GetStargazersCount(), repo.GetArchived(), pushedAt)
			if err != nil {
				return res, err
			}
			if affected > 0 {
				res.Updated++
				continue
			}

			// New repo the curation has never seen — add as software.
			if err := dal.UpsertProject(g.db, newSoftware(repo), model.KindSoftware); err != nil {
				return res, err
			}
			res.Added++
		}

		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}

	logger.Success("github sync:", res.Updated, "updated,", res.Added, "added,", res.Skipped, "skipped")
	return res, nil
}

// classifyErr maps GitHub's rate-limit errors onto ErrRateLimited (with the
// reset time when known), leaving everything else untouched.
func classifyErr(err error) error {
	var rl *github.RateLimitError
	if errors.As(err, &rl) {
		return fmt.Errorf("%w: resets %s", ErrRateLimited, rl.Rate.Reset.Format(time.RFC3339))
	}
	var ab *github.AbuseRateLimitError
	if errors.As(err, &ab) {
		return fmt.Errorf("%w (secondary limit)", ErrRateLimited)
	}
	return err
}

// newSoftware maps a freshly-discovered repo to a minimal software entry.
func newSoftware(repo *github.Repository) model.Project {
	return model.Project{
		ID:          repo.GetName(),
		Name:        repo.GetName(),
		Description: repo.GetDescription(),
		Language:    repo.GetLanguage(),
		Stars:       repo.GetStargazersCount(),
		Tags:        repo.Topics,
		URL:         repo.GetHTMLURL(),
		Website:     repo.GetHomepage(),
		Archived:    repo.GetArchived(),
		Featured:    false,
	}
}
