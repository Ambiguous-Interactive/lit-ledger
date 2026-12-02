# Session 297 · PostgreSQL contract timing

At the start of the session, local and hosted `main` matched `95e673b06f7b`.
Its [required check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46828950617/job/143283569135)
passed. The PostgreSQL job took 345 seconds and finished last. Its database
and service packages reported 85.340 and 106.098 seconds respectively.
[Hosted baseline](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46828950617/job/143280949860)

The candidate runs both Go test packages in one invocation. The packages
use separate databases inside the existing PostgreSQL container. The job
still uses the same test filters and required check. The generated command
contract failed on the old serial configuration and passed after the
change. Go test discovery confirmed 51 repository and migration entry
points and 25 service entry points before and after.

Running both packages against one fresh database produced a real race.
One concurrent run passed after 98 seconds. The next failed after 43
seconds with a duplicate key on `pg_extension_name_index` while the
packages ran the `pg_trgm` migration. The dedicated database removes the
shared extension catalog. Service tests still accept the old test DSN for
local serial runs. The dedicated DSN rejected the shared database in a
negative control before it could create schemas.

The PostgreSQL image starts a temporary Unix socket server during
initialization. CI now checks the TCP listener before it provisions the
service database. The workflow contract rejected the old socket-only
probe and passed with the TCP probe.
[PostgreSQL image entrypoint](https://github.com/docker-library/postgres/blob/master/docker-entrypoint.sh)

An alternating comparison used Go 1.27.4, `GOMAXPROCS=4`, PostgreSQL
15.20, and fresh test databases. Warm local runs took 98 and 72 seconds
serially and 103 and 80 seconds concurrently. Both isolated runs passed
all 76 test entry points and 127 PostgreSQL subtests. One SQLite subtest
was intentionally skipped. Local timings varied enough that they do not
establish a speedup. The hosted PostgreSQL 19 job remains the target for
the timing comparison tracked in [#179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179).

The concurrent [hosted trial](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46834437704/job/143299275936)
passed in 330 seconds. Recent serial jobs took 255, 257, 283, 286, and
345 seconds. The timing evidence did not support switching to parallel
execution. A second local comparison varied only the disposable database's
`synchronous_commit` setting. With the setting on, the serial suite took
56 and 57 seconds. With it off, the suite took 52 and 58 seconds. There was
no repeatable gain, so the workflow keeps its existing durability settings.

The existing job restored its shared Go cache on both the 255-second and
345-second main runs. It still spent about 70 to 105 seconds compiling the
database test package before that package reported test time. The action
skipped saving because the shared primary key was already present. The
next revision keeps the original serial execution and adds the contract
generator to the cache fingerprint, so the PostgreSQL job can save its own
compiled packages. The test command still uses `-count=1`.
[setup-go cache restore](https://github.com/actions/setup-go/blob/v7.1.0/src/cache-restore.ts) ·
[setup-go cache save](https://github.com/actions/setup-go/blob/v7.1.0/src/cache-save.ts)

npm reported the same pending direct updates as the previous session.
The latest Expo (58.1.0) still pins the React pair used by mobile (#318).
TypeScript 7.0.2 is already used for type checking. The latest
`typescript-eslint` (8.74.0) still requires the TypeScript 6 API (#124).
No direct Go module update was available. Dependabot #236 remains red, and
the rebased #203 did not yet have a successful required check.
