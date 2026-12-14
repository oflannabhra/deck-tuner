# Cloud burst: a whole run on GCP T2D Spot

Task `cloud-burst` (work.yaml). The homelab plays a 5,000-game run in
about 14.5 h (measured: `docs/2026-12-14-phase-4-workers-results.md`;
layout in `plans/done/2026-12-13-phase-4-workers.md`). This task adds an
opt-in target that plays a whole staged run on GCP Spot VMs in about 2 h,
then brings it home, where `status.sh`, `reduce.sh` and the checks work
unchanged. The homelab stays the default.

Read first: `docs/2026-12-12-hosting-evaluation.md` ("Cloud burst", "Spot
burst"), `docs/2026-12-13-homelab-bench.md` (same seed, same game across
machines), the worker scripts in `tools/workers/` (`stage.sh`,
`run-chunk.sh`, `status.sh`, `reduce.sh`, `deploy.sh`), and the run-directory
layout in the phase 4 workers plan.

## Decisions (Ben, 2026-12-13)

- **Whole run in GCP.** A staged run goes entirely to Spot VMs. No hybrid
  runs with the homelab, and cloud is not used only to fill a homelab run's gaps.
- **OCI image in Artifact Registry.** It holds the same pins as the forge
  CTs: Temurin 17.0.21.1+2 and Forge 2.0.16 (the tarballs and sha256s in
  the homelab bench doc and the phase 1 results), plus `deck-tuner` and
  `harness.jar` built from the commit. It is private to the project;
  Forge (GPL-3) is not published.
- **GitHub Actions builds and pushes the image to Artifact Registry**
  (`.github/workflows/worker-image.yml`). The repo is public, so the
  workflow authenticates with Workload Identity Federation instead of a
  stored key. The provider trusts only `oflannabhra/deck-tuner` on
  `refs/heads/main`. Pull requests build the image without pushing it.
  The Mac builds the same Dockerfile only to test locally; it never
  pushes.
- **Exit: rerun council-base in GCP.** Phase 3's `aa1` replays identically,
  and then all 5,000 council-base seeds finish in under 3 h for under
  $10. Checks pass, and every game uncensored in both runs is identical
  to the homelab's.
- **New GCP account. The launcher runs on the Mac** with `gcloud auth
  login`, so no key is stored and `secrets.enc.yaml` stays absent. The
  account, billing and budget alert are Ben's (`gcp-account`). The quota
  request is `gcp-quota`.

Defaults this plan picks:

- The image is tagged with the last commit that touched anything inside
  it (`tools/burst/image-tag.sh`: `git log -1 --format=%H --` over the
  image paths). CI and the launcher compute the same tag, so a commit
  that changes only docs or decks reuses the existing image, and a run
  pins it by digest. Image paths: `tools/burst/`, `tools/workers/`,
  `harness/`, `cmd/`, `internal/`, `go.mod`, `go.sum`, `Makefile`,
  `.dockerignore`.
- The build lives in one multi-stage Dockerfile, so it doesn't depend on
  Mac paths:
  - a Go stage cross-builds `deck-tuner`;
  - a fetch stage downloads the Temurin and Forge tarballs and checks
    their sha256;
  - a JDK stage builds `harness.jar` and runs `make harness-test` against
    the fetched Forge;
  - the final stage is `debian:13-slim`.
  Base images and GitHub actions are pinned by digest or commit SHA.
- Region `us-central1`, machine `t2d-standard-32`. T2D runs one thread per
  core, so we run one JVM per vCPU. 4 GB per core is ample for a 1.5 GB
  heap. With 128 cores that is 4 VMs.
- Cloud runs are staged with `--chunk 10`. 5,000 games make 500 chunks
  over 128 workers, so a 25-game chunk tail does not set the wall time,
  and a preemption loses at most 10 games per worker. Chunk boundaries
  don't matter for pairing or diffs, which go by seed.
- Workers claim chunks from GCS on the fly: they create
  `claims/<pass>/NNNN` with `ifGenerationMatch=0`, which succeeds for only
  one worker. Shards are not assigned up front. A second pass (new claim
  prefix) replays only the chunks a preempted VM left without a `done/`
  marker.
- VMs talk to GCS through the JSON API with curl and the metadata
  server's token, so the image doesn't need the gcloud SDK. VMs get no
  external IP; Private Google Access reaches GCS and Artifact Registry.
- Four guards against runaway spend: the VM deletes itself when no chunk
  is left (custom role, conditioned on `dt-` instance names);
  `--max-run-duration=4h` with `--instance-termination-action=DELETE`;
  `burst.sh sweep`; and the $25/mo budget alert (which warns but does not
  cap).
- The hosting evaluation's consistency rule (one machine type per
  experiment, both arms of a pair on the same worker) is kept only as the
  default of one experiment in one place. The bench showed pairs can span
  machines at `ai_timeout_sec: 300`, and step 6 checks that on Zen 3.

## Layout

```
.github/workflows/worker-image.yml   build on PRs; build + push to GAR on main and workflow_dispatch
.dockerignore       keeps build/, runs/, decks/, docs/ out of the context
tools/burst/
  Dockerfile        multi-stage: go build, fetch + sha256, javac + harness-test, final debian:13-slim + curl;
                    /opt/deck-tuner/{jdk,forge-2.0.16,bin/<tag>}, bin/current -> <tag>
  pins.sha256       Temurin and Forge tarball URLs and checksums
  image-tag.sh      prints the image tag for a commit (default HEAD); used by CI, image.sh, burst.sh
  image.sh          local build only: deck-tuner-worker:<tag> for linux/amd64 (no push)
  store.sh          sourced: store_get/put/ls/claim for gs:// (curl) and file:// (tests)
  worker.sh         runs in the container: claim, run-chunk.sh, upload, self-delete
  startup.sh        COS startup script: docker login with the metadata token, docker run worker.sh
  burst.sh          Mac launcher: push | launch | status | pull | sweep
  burst.env         PROJECT, REGION, BUCKET, REPO, WORKER_SA, MACHINE_TYPE, PRICE_CORE_HOUR (no secrets)
  setup-gcp.sh      idempotent one-time project setup
experiments/council-base-gcp.yaml
```

In the bucket, `gs://$BUCKET/runs/<experiment>/` mirrors a run directory:
`run.env jobs.jsonl chunks/ decks/` (pushed), and `claims/<pass>/
events/ results/ logs/ done/` (written by workers). A lifecycle rule
deletes objects after 30 days. The home copy is on the share.

## Steps

Steps 1-4 run offline on the Mac and need only `plan-reduce` merged.
Step 5 needs `gcp-account` and `gcp-quota` done. Steps 5-7 create billable
resources: start each one only when Ben says go. The first image push
also needs main on GitHub, and only Ben pushes.

1. **Worker image.** `tools/burst/Dockerfile`, `.dockerignore`,
   `pins.sha256`, `image-tag.sh`, `image.sh`. The build context is the
   repo root.
   - The Go stage runs `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build
     ./cmd/deck-tuner` on `golang:1.27` (pinned by digest).
   - The fetch stage curls the Temurin 17.0.21.1+2 linux-x64 tarball
     (Adoptium release asset) and `forge-installer-2.0.16.tar.bz2` (the
     Card-Forge `forge-2.0.16` release asset). It checks both against
     `pins.sha256` and fails the build on a mismatch. The Forge digest is
     the one recorded in the phase 1 results; the Temurin digest is
     Adoptium's published one, recorded in the file.
   - The harness stage runs `make harness harness-test
     FORGE_DIR=/opt/deck-tuner/forge-2.0.16
     JAVA_HOME=/opt/deck-tuner/jdk`, on the fetched JDK, so no second
     JDK is involved.
   - The final stage copies `jdk/`, `forge-2.0.16/`, `bin/<tag>/{deck-tuner,
     harness.jar,tools/}` (with `tools/workers/*.sh`, `checks.sql` and
     `tools/burst/*.sh`), and the `bin/current` link. It also writes
     `bin/<tag>/SHA` and labels the image
     `org.opencontainers.image.revision=<tag>`.
   `image-tag.sh [REV]` prints the tag, and exits 1 if the image paths are
   dirty in the worktree when REV is HEAD. `image.sh` runs `docker buildx
   build --platform linux/amd64 -f tools/burst/Dockerfile -t
   deck-tuner-worker:$(image-tag.sh) .` locally; it has no push option.
   Verify:
   - the image builds on the Mac from a clean tree, and harness-test
     passes inside the build;
   - in the container, `java -version` says Temurin 17.0.21.1+2, and
     `bin/current/SHA` equals `image-tag.sh`;
   - under Rosetta, run `run-chunk.sh` in the container on a bind-mounted
     run dir of phase 3 `aa1` seeds 1-2 (`stage.sh --jobs ... --deck-rev
     ef57c6f`, as in phase 4 step 6). `deck-tuner events diff` against the
     Mac's `aa1.events.jsonl` shows both games identical, which also
     checks that a javac-on-Temurin jar plays like the Mac-built one;
   - the image is under 1 GB;
   - a commit that touches only `docs/` leaves `image-tag.sh` unchanged.

2. **CI workflow.** `.github/workflows/worker-image.yml`:
   - **Triggers:** `push` to `main` filtered to the image paths,
     `pull_request` with the same paths, and `workflow_dispatch`.
   - **Settings:** `concurrency: worker-image-${{ github.ref }}`;
     permissions `contents: read`, plus `id-token: write` only on the push
     job.
   - **Shared steps:** checkout with `fetch-depth: 0` (image-tag.sh reads
     history), `tools/burst/image-tag.sh`, then
     `docker/setup-buildx-action`. On pull requests,
     `docker/build-push-action` runs with `push: false` and the gha cache,
     and nothing else happens.
   - **On main and dispatch:**
     `google-github-actions/auth` with `workload_identity_provider: ${{
     vars.GCP_WIF_PROVIDER }}`, `service_account: ${{ vars.GCP_IMAGE_SA
     }}` and `token_format: access_token`, then `docker/login-action` to
     `${{ vars.GAR_HOST }}` with that token. If `docker manifest inspect
     $IMAGE:$TAG` finds the tag, it skips the build (it never overwrites
     a tag). Otherwise it builds and pushes `$IMAGE:$TAG` with the gha
     cache, and writes the digest to the job summary.
   - **Pinning and logs:** every action is pinned by full commit SHA with
     a version comment. The Forge and Temurin URLs live only in
     `pins.sha256`. No secrets: the repo variables hold resource names,
     not credentials.
   Verify: `actionlint` is clean, and `zizmor` (GitHub Actions security
   lint) is clean or each finding is explained in a comment. The real
   push is tested in step 5.

3. **Store and worker.** `store.sh` provides `store_get KEY FILE`,
   `store_put FILE KEY`, `store_ls PREFIX` and `store_claim KEY`. A claim
   exits 0 if it created the object and 1 if the object exists; any other
   result is an error. `gs://` uses curl against
   `storage.googleapis.com` with a cached metadata token (refresh at 50
   min) and `ifGenerationMatch=0` for claims. `file://` uses `set -C` for
   claims and is only for tests. `DT_GCS_API` overrides the endpoint.
   `worker.sh` takes env `DT_STORE` (run prefix), `DT_PASS` (default 1),
   `DT_SLOTS` (default `nproc`) and `DT_SELF_DELETE` (0|1):
   - copy the run skeleton to `/work/run`;
   - start `DT_SLOTS` loops, each walking `chunks/` from offset
     `i * total / slots` with wraparound: skip a chunk if `done/C` is in the
     store (refresh the listing each lap), else claim `claims/$PASS/C`,
     then `run-chunk.sh /work/run C`. On success it uploads
     `events/C.jsonl.gz`, `results/C.results.jsonl`, `logs/C.log`, and
     `done/C` last. On failure it uploads the log as `logs/C.fail.<host>`
     and moves on, so the next pass retries the chunk;
   - a loop ends after a full lap that claims nothing;
   - when all loops have ended, if `DT_SELF_DELETE=1`, it sends `DELETE` on
     its own instance through the Compute REST API (name, zone and project
     from the metadata server).
   Everything is logged to stdout, so it reaches the serial console.
   Verify on the Mac with a `file://` store:
   - stage `experiments/smoke.yaml` (16 games) with `--chunk 4`;
   - run two `worker.sh` processes at `DT_SLOTS=2`. Every chunk is done
     exactly once (4 claims, 4 `done/`), and `reduce.sh` on the result
     passes its checks;
   - restage, `kill -9` one worker process mid-chunk, let the other
     finish, then run `DT_PASS=2`. Every chunk is done, `reduce` counts 16
     distinct games, and the killed chunk's pass-1 claim is ignored;
   - `shellcheck tools/burst/*.sh` is clean.

4. **Launcher.** `burst.sh`, `startup.sh`, `burst.env` (values filled in
   at step 5).
   - `push RUN_DIR`: refuses if the prefix exists. It resolves
     `$GAR_HOST/$PROJECT/$REPO/deck-tuner-worker:$(image-tag.sh)` to a
     digest (`gcloud artifacts docker images describe`). If the tag is
     missing it refuses, saying to push main or run `gh workflow run
     worker-image.yml`. It rsyncs the skeleton and appends `IMAGE` (by
     digest), `IMAGE_TAG`, `MACHINE_TYPE` and `REGION` to the pushed
     `run.env`.
   - `launch RUN_DIR --vms N [--pass P] [--type T] [--max-hours H]
     [--dry-run]`: `gcloud compute instances bulk insert --region $REGION
     --count N --name-pattern dt-<exp>-p<P>-### --provisioning-model SPOT
     --instance-termination-action DELETE --max-run-duration ${H}h
     --no-address --service-account $WORKER_SA --scopes cloud-platform
     --image-family cos-stable --image-project cos-cloud
     --boot-disk-size 20GB --labels deck-tuner-run=<exp>
     --metadata dt-image=...,dt-store=...,dt-pass=P
     --metadata-from-file startup-script=tools/burst/startup.sh`. The
     experiment id is turned into a valid instance name (lowercase, `-`,
     at most 63 characters). `launch` refuses while instances of an
     earlier pass of the same run are up, so passes never overlap.
   - `status RUN_DIR`: lists instances by label (name, zone, status,
     age), counts `done/` and claims, estimates the cost so far as
     instance-hours × cores × `PRICE_CORE_HOUR`, pulls `results/`, and
     runs `status.sh` on the local copy.
   - `pull RUN_DIR`: `gcloud storage rsync` of `events/ results/ logs/
     done/` into the local run dir.
   - `sweep [EXP]`: deletes every instance labelled `deck-tuner-run` (or
     only that run's).
   `startup.sh` reads the `dt-*` metadata, runs `docker login -u
   oauth2accesstoken` with the metadata token, then `docker run --rm
   --network host -e DT_STORE -e DT_PASS -e DT_SELF_DELETE=1 IMAGE
   /opt/deck-tuner/bin/current/tools/worker.sh`.
   Verify: `launch --dry-run` prints the full command for council-base-gcp
   with the expected names and labels. `startup.sh` and `burst.sh` are
   shellcheck clean. `push`, `pull` and `status` work against a `file://`
   prefix where they touch only storage.

5. **GCP setup and the first CI push.** The Mac needs `brew install --cask
   gcloud-cli` and Ben's `! gcloud auth login`. Then `setup-gcp.sh`
   (idempotent; it reads `burst.env`):
   - enable the compute, artifactregistry, storage and iam APIs;
   - create an Artifact Registry docker repo `deck-tuner` in `$REGION`;
   - create the bucket `gs://$PROJECT-deck-tuner` (uniform access,
     30-day delete lifecycle);
   - enable Private Google Access on the `default` subnet in `$REGION`;
   - create the worker service account `dt-worker` with
     `roles/storage.objectAdmin` on the bucket,
     `roles/artifactregistry.reader` on the repo, and a custom role
     `deckTunerSelfDelete` (`compute.instances.delete`, `.get`) bound with
     the condition `resource.name.extract("/instances/{n}").startsWith("dt-")`;
   - create the Workload Identity pool `github` and the OIDC provider
     `github` (issuer `https://token.actions.githubusercontent.com`):
     - attribute mapping `google.subject=assertion.sub`,
       `attribute.repository=assertion.repository`,
       `attribute.ref=assertion.ref`;
     - attribute condition `assertion.repository ==
       'oflannabhra/deck-tuner' && assertion.ref == 'refs/heads/main'`;
   - create the service account `dt-image-pusher` with
     `roles/artifactregistry.writer` on the repo only, and
     `roles/iam.workloadIdentityUser` for
     `principalSet://iam.googleapis.com/<pool>/attribute.repository/oflannabhra/deck-tuner`;
   - set the GitHub repo variables with `gh variable set`:
     `GCP_WIF_PROVIDER` (the provider's full resource name),
     `GCP_IMAGE_SA` and `GAR_HOST` (`us-central1-docker.pkg.dev`), plus
     `GAR_IMAGE` (`$GAR_HOST/$PROJECT/deck-tuner/deck-tuner-worker`).
   Then Ben pushes main, or says push. That triggers the workflow, or
   it is run with `gh workflow run worker-image.yml`.
   Verify:
   - re-running `setup-gcp.sh` changes nothing;
   - `gcloud compute regions describe $REGION` shows the granted Spot/T2D
     CPU quota of at least 128;
   - the workflow run is green, and
     `deck-tuner-worker:$(image-tag.sh)` resolves in Artifact Registry
     with the digest in the run summary;
   - a rerun of the workflow skips the build;
   - the provider's attribute condition reads as above (`gcloud iam
     workload-identity-pools providers describe`).

6. **Cloud smoke and replay on one VM.** Stage the phase 3 `aa1` replay as
   `replay-gcp` (`--deck-rev ef57c6f --chunk 5`), push it, and `launch
   --vms 1 --type t2d-standard-8`.
   Verify:
   - 20/20 games hash identical to the Mac's `aa1.events.jsonl` (`events
     diff`);
   - the VM deleted itself after the queue emptied, and `sweep` finds
     nothing;
   - the serial log is clean;
   - games per hour per core is measured: this replaces the evaluation's
     1.3-1.5× guess and sets `--vms` for step 7.

7. **Exit run: `council-base-gcp`.** `experiments/council-base-gcp.yaml`
   is `council-base.yaml` with only `experiment:` and the comment changed.
   Seeds don't depend on the experiment id (`docs/jobs-jsonl.md`). Steps:
   - stage with `--chunk 10`, push, and launch 4 × `t2d-standard-32`, or
     whatever the quota allows;
   - run `burst.sh status` about every 30 min;
   - when no instances remain and chunks lack `done/`, run `launch --pass
     2` (expected after preemptions, not hand-holding; record how many
     chunks it replayed);
   - pull, then `reduce.sh`;
   - rsync the homelab's `council-base/events/` from forge-1, concatenate
     each side's events, and run `events diff`;
   - rsync the GCP run dir to `forge@forge-1:/srv/deck-tuner/runs/council-base-gcp/`.
   Verify:
   - all 500 chunks are done within 3 h of the first launch;
   - checks pass and fewer than 2% of games are censored;
   - every game uncensored in both runs is identical;
   - Ben reads the cost in Billing > Reports the next day, and it is
     under $10;
   - `sweep` finds nothing.

8. **Record.** `docs/2026-12-XX-cloud-burst-results.md` (dated the day
   written) covers: games/h per VM and per core against a mini's worker,
   wall time, preemptions and passes, cost, the replay and diff results,
   and the burst-or-wait arithmetic (homelab hours against GCP dollars
   per 5,000 games). STATE.md gets the burst target under "What exists"
   (project, region, bucket and repo names; the `burst.sh` commands), the
   measured per-core rate, and that same-seed play holds on Zen 3. Copy
   `results.sqlite`, `status.txt` and `checks.txt` to
   `~/.local/share/deck-tuner/runs/council-base-gcp-<date>/`.

## Exit

`council-base-gcp` (the 5,000 council-base seeds) completes on GCP T2D
Spot within 3 h for under $10. `reduce` checks pass, every game
uncensored in both runs is identical to the homelab's council-base, and
no instance outlives the run.

## If it fails

- **Quota refused or small.** Run what is granted (t2d-standard-8 VMs)
  and re-request with the step 6 numbers as justification. Another T2D
  region also works. AWS c7a Spot is the fallback; it needs only a
  `store.sh` S3 backend and a launcher variant.
- **Spot capacity short.** Rerun `launch` later, or in another region. An
  on-demand T2D pass of the rest is roughly 3-4× the price; ask Ben first.
- **Replay differs on Zen 3.** Diff the first divergent record. The JDK
  is the same build as the CTs, so suspect CPU-dependent math (an
  intrinsic) or an AI deadline near-miss under load (check
  `censor_reason`). Rerun that seed at `DT_SLOTS=1` to tell them apart.
  If it reproduces, burst runs stand alone and must never be paired with
  homelab games. Record that in STATE.
- **A VM does not delete itself.** Read its serial log for the worker's
  exit. `max-run-duration` deletes it by 4 h anyway, and `sweep` deletes
  it at once. Fix the role condition before the next run.
- **The CI push is denied.** Check the token's `sub`, `repository` and
  `ref` claims against the provider's condition: the auth step prints
  the subject. Also check that `dt-image-pusher`'s `workloadIdentityUser`
  binding names the pool's full resource path.
- **The CI-built jar plays differently from the Mac's** (step 1's Rosetta
  replay or step 6). Compare javac versions. The image builds with
  Temurin's javac at `--release 17`, the Mac with Homebrew's. Building
  the jar on the Mac and copying it in would split the cause.
- **Image pull is slow or fails.** Check Private Google Access on the
  subnet and the worker SA's registry role. `docker pull` time shows in
  the serial log.
