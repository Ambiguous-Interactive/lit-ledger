package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// leaseInterval records one contender's hold window in the two-process
// exclusivity gate so the assertions can prove held intervals never overlap.
type leaseInterval struct {
	owner string
	start time.Time
	end   time.Time
}

// TestJobLeaseTwoProcessesExclusiveContract is the S5 concurrency gate: two
// server processes against one database must never both run the same
// background job. The first subtest pins acquire/renew/release/expiry
// semantics on a fresh store (dual dialect, Postgres in CI); the second
// drives two independent connection pools — the process boundary a rolling
// deploy actually produces — through contending lease rounds and asserts the
// held intervals never overlap.
//
// The test calls runRepositoryContract directly (at top level, no helper
// indirection) so cmd/generate-postgres-contract-step discovers it and the
// Postgres arms run in CI's repository-contracts step.
func TestJobLeaseTwoProcessesExclusiveContract(t *testing.T) {
	runRepositoryContract(t, "job_leases", func(t *testing.T, database *DB) {
		runJobLeaseSemanticsContract(t, database)
	})

	t.Run("two processes, one database", func(t *testing.T) {
		t.Run("sqlite", func(t *testing.T) {
			storePath := filepath.Join(t.TempDir(), "job-leases-exclusive-contract.db")
			d := dialect.NewSQLite()
			first, err := NewDBWithDialect(d, storePath, 1)
			if err != nil {
				t.Fatalf("NewDBWithDialect(sqlite, first process) returned error: %v", err)
			}
			t.Cleanup(func() {
				if err := first.Close(); err != nil {
					t.Errorf("Close(sqlite, first process) returned error: %v", err)
				}
			})
			if err := RunMigrationsWithDialect(context.Background(), first.Writer(), d); err != nil {
				t.Fatalf("RunMigrationsWithDialect(sqlite) returned error: %v", err)
			}
			second, err := NewDBWithDialect(d, storePath, 1)
			if err != nil {
				t.Fatalf("NewDBWithDialect(sqlite, second process) returned error: %v", err)
			}
			t.Cleanup(func() {
				if err := second.Close(); err != nil {
					t.Errorf("Close(sqlite, second process) returned error: %v", err)
				}
			})
			runJobLeaseExclusivityGate(t, first, second)
		})

		t.Run("postgres", func(t *testing.T) {
			dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
			if dsn == "" {
				t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres database to run the two-process lease gate")
			}
			d := dialect.NewPostgres()
			schemaName := newRepositoryContractPostgresSchema(t, d, "job_leases_exclusive", dsn)
			schemaDSN := repositoryContractPostgresDSNWithSearchPath(t, dsn, schemaName)
			first, err := NewDBWithDialect(d, schemaDSN, 1)
			if err != nil {
				t.Fatalf("NewDBWithDialect(postgres, first process) returned error: %v", err)
			}
			t.Cleanup(func() {
				if err := first.Close(); err != nil {
					t.Errorf("Close(postgres, first process) returned error: %v", err)
				}
			})
			if err := RunMigrationsWithDialect(context.Background(), first.Writer(), d); err != nil {
				t.Fatalf("RunMigrationsWithDialect(postgres) returned error: %v", err)
			}
			second, err := NewDBWithDialect(d, schemaDSN, 1)
			if err != nil {
				t.Fatalf("NewDBWithDialect(postgres, second process) returned error: %v", err)
			}
			t.Cleanup(func() {
				if err := second.Close(); err != nil {
					t.Errorf("Close(postgres, second process) returned error: %v", err)
				}
			})
			runJobLeaseExclusivityGate(t, first, second)
		})
	})
}

// runJobLeaseSemanticsContract pins the lease primitive's behavior on a
// single fresh store: exclusive acquire, non-owner renew refusal, owner
// release, and expired-lease steal.
func runJobLeaseSemanticsContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewJobLeaseRepository(database)

	for name, tc := range map[string]struct {
		jobName    string
		ownerToken string
		ttl        time.Duration
		wantErr    bool
	}{
		"empty job name":    {ownerToken: "owner", ttl: time.Minute, wantErr: true},
		"empty owner token": {jobName: "validated-job", ttl: time.Minute, wantErr: true},
		"zero ttl":          {jobName: "validated-job", ownerToken: "owner", wantErr: true},
		"negative ttl":      {jobName: "validated-job", ownerToken: "owner", ttl: -time.Second, wantErr: true},
	} {
		acquired, err := repo.TryAcquire(ctx, tc.jobName, tc.ownerToken, tc.ttl)
		if !tc.wantErr {
			continue
		}
		if err == nil || acquired {
			t.Fatalf("TryAcquire(%s) = (%v, %v), want (false, validation error)", name, acquired, err)
		}
	}

	// First acquire wins.
	acquired, err := repo.TryAcquire(ctx, "semantics-job", "process-a", 500*time.Millisecond)
	if err != nil {
		t.Fatalf("TryAcquire(first owner) returned error: %v", err)
	}
	if !acquired {
		t.Fatal("TryAcquire(first owner) on an uncontended lease returned acquired=false, want true")
	}

	// A second owner cannot take the unexpired lease.
	acquired, err = repo.TryAcquire(ctx, "semantics-job", "process-b", 500*time.Millisecond)
	if err != nil {
		t.Fatalf("TryAcquire(second owner) returned error: %v", err)
	}
	if acquired {
		t.Fatal("TryAcquire(second owner) stole an unexpired lease, want acquired=false")
	}

	// Renew by the owner extends the hold; renew by anyone else is refused.
	renewed, err := repo.Renew(ctx, "semantics-job", "process-a", time.Minute)
	if err != nil {
		t.Fatalf("Renew(owner) returned error: %v", err)
	}
	if !renewed {
		t.Fatal("Renew(owner) returned renewed=false, want true")
	}
	renewed, err = repo.Renew(ctx, "semantics-job", "process-b", time.Minute)
	if err != nil {
		t.Fatalf("Renew(non-owner) returned error: %v", err)
	}
	if renewed {
		t.Fatal("Renew(non-owner) renewed a lease it does not hold, want renewed=false")
	}

	// Release is owner-scoped: a non-owner's delete removes nothing, and the
	// owner's release lets the next owner acquire.
	if err := repo.Release(ctx, "semantics-job", "process-b"); err != nil {
		t.Fatalf("Release(non-owner) returned error: %v", err)
	}
	acquired, err = repo.TryAcquire(ctx, "semantics-job", "process-c", time.Minute)
	if err != nil {
		t.Fatalf("TryAcquire(after non-owner release) returned error: %v", err)
	}
	if acquired {
		t.Fatal("a non-owner release removed the holder's lease, want the lease to survive")
	}
	if err := repo.Release(ctx, "semantics-job", "process-a"); err != nil {
		t.Fatalf("Release(owner) returned error: %v", err)
	}
	acquired, err = repo.TryAcquire(ctx, "semantics-job", "process-c", time.Minute)
	if err != nil {
		t.Fatalf("TryAcquire(after owner release) returned error: %v", err)
	}
	if !acquired {
		t.Fatal("TryAcquire(after owner release) returned acquired=false, want true")
	}
	if err := repo.Release(ctx, "semantics-job", "process-c"); err != nil {
		t.Fatalf("Release(released lease) returned error: %v", err)
	}

	// An expired lease is stolen by the next acquirer rather than blocking
	// the job forever (the crashed-holder recovery path).
	acquired, err = repo.TryAcquire(ctx, "semantics-job", "process-a", time.Nanosecond)
	if err != nil {
		t.Fatalf("TryAcquire(expiring lease) returned error: %v", err)
	}
	if !acquired {
		t.Fatal("TryAcquire(expiring lease) returned acquired=false, want true")
	}
	time.Sleep(50 * time.Millisecond)
	acquired, err = repo.TryAcquire(ctx, "semantics-job", "process-b", time.Minute)
	if err != nil {
		t.Fatalf("TryAcquire(expired lease) returned error: %v", err)
	}
	if !acquired {
		t.Fatal("TryAcquire(expired lease) did not steal the lease, want acquired=true")
	}

	// A closed store turns every lease operation into an error rather than
	// a silent "you hold the lease" verdict.
	if err := database.Close(); err != nil {
		t.Fatalf("Close() returned error: %v", err)
	}
	if _, err := repo.TryAcquire(ctx, "semantics-job", "process-a", time.Minute); err == nil {
		t.Fatal("TryAcquire on a closed store returned nil error, want an error")
	}
	if _, err := repo.Renew(ctx, "semantics-job", "process-b", time.Minute); err == nil {
		t.Fatal("Renew on a closed store returned nil error, want an error")
	}
	if err := repo.Release(ctx, "semantics-job", "process-b"); err == nil {
		t.Fatal("Release on a closed store returned nil error, want an error")
	}
}

// runJobLeaseExclusivityGate is the deploy-overlap gate: two independent
// pools (the old and the new container) contend for one job lease. Every
// contender must win the same number of rounds, no two holds may overlap,
// and a holder's renew must keep the lease through its extended window.
func runJobLeaseExclusivityGate(t *testing.T, first, second *DB) {
	t.Helper()

	const (
		jobName       = "deploy-overlap-job"
		leaseTTL      = 2 * time.Second
		holdDuration  = 20 * time.Millisecond
		roundsPerProc = 4
		gateTimeout   = 60 * time.Second
	)

	ctx, cancel := context.WithTimeout(context.Background(), gateTimeout)
	defer cancel()

	type outcome struct {
		owner    string
		interval leaseInterval
		err      error
	}
	owners := []struct {
		name  string
		store *DB
	}{
		{name: "old-container", store: first},
		{name: "new-container", store: second},
	}

	outcomes := make([][]outcome, len(owners))
	var wg sync.WaitGroup
	for i, owner := range owners {
		wg.Add(1)
		go func(slot int, owner struct {
			name  string
			store *DB
		}) {
			defer wg.Done()
			repo := NewJobLeaseRepository(owner.store)
			local := make([]outcome, 0, roundsPerProc)
			for round := 0; round < roundsPerProc; round++ {
				for {
					if ctx.Err() != nil {
						local = append(local, outcome{owner: owner.name, err: fmt.Errorf("gate deadline exceeded: %w", ctx.Err())})
						break
					}
					acquired, err := repo.TryAcquire(ctx, jobName, owner.name, leaseTTL)
					if err != nil {
						local = append(local, outcome{owner: owner.name, err: fmt.Errorf("TryAcquire: %w", err)})
						break
					}
					if !acquired {
						time.Sleep(2 * time.Millisecond)
						continue
					}
					// Sample the hold's start only after the row win: the
					// acquire call can block on a writer lock until the
					// previous holder's release commits, so a pre-acquire
					// timestamp would predate the win and could overlap the
					// predecessor's recorded hold without any lease overlap.
					start := time.Now()
					// Renew mid-hold the way a long tick would, so the gate
					// also proves a renewed lease stays exclusive.
					renewed, err := repo.Renew(ctx, jobName, owner.name, leaseTTL)
					if err != nil {
						local = append(local, outcome{owner: owner.name, err: fmt.Errorf("Renew: %w", err)})
						break
					}
					if !renewed {
						local = append(local, outcome{owner: owner.name, err: errors.New("renew lost a freshly acquired lease")})
						break
					}
					time.Sleep(holdDuration)
					// Sample the hold's end BEFORE releasing: the release is
					// bookkeeping, not protected work, and the next acquirer
					// can only win once the row is gone. An end timestamp
					// taken after Release would let a successor's start
					// precede this holder's recorded end while the lease
					// itself never overlapped.
					holdEnd := time.Now()
					if err := repo.Release(ctx, jobName, owner.name); err != nil {
						local = append(local, outcome{owner: owner.name, err: fmt.Errorf("Release: %w", err)})
						break
					}
					local = append(local, outcome{owner: owner.name, interval: leaseInterval{
						owner: owner.name,
						start: start,
						end:   holdEnd,
					}})
					break
				}
			}
			outcomes[slot] = local
		}(i, owner)
	}
	wg.Wait()

	wins := map[string]int{}
	all := make([]leaseInterval, 0, len(owners)*roundsPerProc)
	for _, per := range outcomes {
		for _, o := range per {
			if o.err != nil {
				t.Fatalf("contender %s failed the exclusivity gate: %v", o.owner, o.err)
			}
			wins[o.owner]++
			all = append(all, o.interval)
		}
	}
	for _, owner := range owners {
		if wins[owner.name] != roundsPerProc {
			t.Fatalf("contender %s won %d rounds, want %d", owner.name, wins[owner.name], roundsPerProc)
		}
	}

	sort.Slice(all, func(i, j int) bool { return all[i].start.Before(all[j].start) })
	for i := 1; i < len(all); i++ {
		if all[i].start.Before(all[i-1].end) {
			t.Fatalf("lease holds overlapped: %s held %v..%v while %s held %v..%v — two processes ran the same job",
				all[i-1].owner, all[i-1].start, all[i-1].end,
				all[i].owner, all[i].start, all[i].end)
		}
	}
}

// TestLeaseTTLToMillisRoundsUpWithoutOverflow pins the TTL conversion:
// fractional milliseconds round up (a 1.5ms lease stores 2ms), and the
// maximum duration cannot overflow the rounding addition into the 1ms
// floor.
func TestLeaseTTLToMillisRoundsUpWithoutOverflow(t *testing.T) {
	if got := leaseTTLToMillis(1500 * time.Microsecond); got != 2 {
		t.Errorf("leaseTTLToMillis(1.5ms) = %d, want 2", got)
	}
	want := int64((1<<63 - 1) / int64(time.Millisecond))
	if got := leaseTTLToMillis(time.Duration(1<<63 - 1)); got != want+1 {
		t.Errorf("leaseTTLToMillis(max) = %d, want %d (full count plus the rounding step, no overflow)", got, want+1)
	}
	if got := leaseTTLToMillis(time.Nanosecond); got != 1 {
		t.Errorf("leaseTTLToMillis(1ns) = %d, want the 1ms floor", got)
	}
}
