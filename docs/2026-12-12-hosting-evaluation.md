# Where the sim workers run: homelab vs cloud

Date: 2026-12-12. Input to the open question on `plan-reduce` ("where the
workers run"). Nothing here changes the design docs.

## Bottom line

- Run routine experiments on the homelab: one CPU-pinned worker LXC per node,
  4 to 5 workers each, overnight. Marginal cost is electricity, well under
  $1 per iteration.
- Add a burst target only if waiting overnight starts to hurt. GCP T2D Spot is
  the cheapest per physical core (about $1 per iteration, about an hour of wall
  time); AWS c7a Spot is the alternative at about $2.
- Skip Cloudflare: Workers cannot run a JVM, and Containers are the most
  expensive per core with a 4-vCPU instance cap.
- Skip Hetzner. Since the June 15, 2026 price change, dedicated-vCPU cloud
  servers cost more per core than AWS on demand. A dedicated AX42 costs
  about €97 a month and finishes an iteration no faster than the homelab.
- The deciding number is still unmeasured: CPU seconds per game. Phase 1
  should measure it, plus the A-vs-A mismatch rate, on the homelab under
  normal background load.

## Workload being priced

- One iteration is about 10,000 games (baseline plus package run; design
  "The loop").
- CPU per game: 30 to 90 s on one i5-10500T core (design estimate, unmeasured).
  Midpoint 60 s gives about **167 core-hours on the homelab**.
- Zen 3 and Zen 4 cloud cores are estimated at 1.3 to 1.5 times faster per core
  for single-threaded Java (my estimate, unmeasured). That gives about **110 to
  130 core-hours per iteration in the cloud**.
- One worker per *physical* core (AI wall-clock timeouts; design "Threats to
  repeatability"). This matters for cloud billing: on most instance types a vCPU
  is a hyperthread, so one physical core costs two vCPUs. AWS c7a and GCP T2D
  turn SMT off, so one vCPU is one physical core.
- Memory: 1.3 GB per JVM with peaks to 1.7 GB (third-party figure).
- Data: event files are tens of KB per game, so an iteration produces hundreds
  of MB. Egress is free or close to it everywhere.

## Cost per iteration

| Option | Physical core | Approx. $/core-hour | Per iteration | Wall time | Notes |
| --- | --- | --- | --- | --- | --- |
| Homelab, 12 to 15 pinned workers | i5-10500T | electricity only | **< $0.50** (about 1.5 to 2 kWh at an assumed $0.15/kWh) | 11 to 14 h at 60 s/game; 7 to 21 h across the 30 to 90 s range | Shares nodes with HA guests |
| GCP T2D Spot | Zen 3, SMT off | ~$0.006 incl. 2 GB RAM | **~$1** | ~1 h on 120 cores | Cheapest. Needs a Spot CPU quota increase |
| AWS c7a Spot | Zen 4, SMT off | ~$0.013 to $0.018 | **~$2** | ~1 h | New accounts start with a low Spot vCPU limit |
| AWS c7a on demand | Zen 4, SMT off | ~$0.05 | ~$6 | ~1 h | No interruptions |
| GCP C4D Spot | Zen 5, SMT on | ~$0.03 (2 vCPU + RAM) | ~$3 to $4 | ~1 h | Faster per core; not needed |
| Hetzner Cloud CCX | EPYC, dedicated vCPU (SMT) | ~€0.05 (2 vCPU at €17 to €21.50/vCPU-month) | ~€6 | ~1 h if server limits allow | Prices more than doubled on 2026-06-15. A stopped server still bills, so delete it |
| DigitalOcean CPU-optimized | dedicated vCPU (SMT) | ~$0.06 (from memory, not checked) | ~$7 | ~1 h | You already use `doctl` and GHCR |
| Cloudflare Containers | vCPU, max 4 per instance | $0.072/vCPU-hour + memory | ~$10 to $14 | depends on fan-out | Built around Durable Objects request lifecycles, not batch |
| Hetzner AX42 (monthly) | Ryzen 8C/16T, 64 GB | €97.30/mo + €49 setup | n/a (flat) | ~14 h on 8 cores | The homelab's throughput at about $105 a month |
| Existing droplet | small shared | n/a | n/a | n/a | Would starve longbox and the other services. No |

Monthly, at two iterations a week (about 9 a month): homelab about $4, GCP
Spot about $9, AWS Spot about $18, Hetzner Cloud or DigitalOcean $55 to $65,
Cloudflare about $110, and a dedicated AX42 about $105 whether it is used or not.

The money is small everywhere except Cloudflare and dedicated servers. The
real trade-off is wall time against complexity and interference.

## Homelab: what it takes and what it risks

Live on 2026-12-12: each node has 12 threads (6 physical cores). Available
memory is meph 17 GB, rivendell 20 GB, minas-tirith 19 GB. Load is under 0.5.

**Setup (small, all with existing patterns):**

- One unprivileged Debian 13 LXC per node, with a pinned JDK and Forge build.
  - CPU-pin it with `lxc.cgroup2.cpuset.cpus` to 4 or 5 physical cores, plus
    their hyperthread siblings left idle. Keep the guests on the remaining
    cores.
  - Set `cpuunits` low and `memory` to about 8 GB, and leave swap off.
  - Use no HA, no replication and no PBS backup for these CTs. Event files go
    to an NFS share on the UNAS, not the rootfs.
- Run a coordinator from CT 110 or the Mac: GNU parallel over SSH, as the
  design already says. Setting this up is a `cluster/` script plus an
  `area: cluster` task in homelab.

**Risks:**

- **Interference with live services.** homebridge (HKSV transcodes, rivendell),
  Jellyfin (minas-tirith) and Immich ML (minas-tirith) all spike CPU. Pinning
  protects the guests from the workers. It also protects worker timing from
  the guests, which matters for the next risk.
- **Determinism.** Forge's AI has a 5 s wall-clock decision timeout. A load
  spike during one arm of a pair can change that arm's decision and break the
  pair. The A-vs-A control rate detects this. Phase 1 should measure it under
  normal background load, not on an idle box.
- **HA headroom.** If a node fails, its HA guests move onto the other two.
  The workers must be capped and killable, so failover never competes with
  them for RAM.
- **Wall time.** About 12 to 14 h per iteration at 60 s/game. If phase 1
  measures 90 s or more, "two overnight runs per iteration" becomes two full
  days.
- **Power events.** Load shortens UPS runtime, and the NUT shutdown hooks are
  still open homelab tasks. Workers must be safe to kill mid-run, which job-line
  claiming already allows.
- **Thermals and noise.** T-series minis hold about 35 W sustained. That is
  fine, but the fans will be audible overnight.
- **Not k3s.** The agents are 4c/4GB VMs, and Jobs add moving parts without
  adding capacity.

## Cloud burst: what it takes

The design suits ephemeral compute: no daemon, files only, and independent
job lines.

- **One OCI image** (JDK, Forge build, harness) pushed to GHCR. The same image
  runs in the homelab LXC (via podman) or as a plain tarball, so the two
  environments cannot drift.
- **Launch script:** create N Spot VMs with cloud-init and give each a shard
  of `jobs.jsonl`. Each VM uploads gzipped events to a bucket (GCS or S3) or
  rsyncs them home over Tailscale, then deletes itself.
  - Auto-delete guard on GCP: `--max-run-duration` with
    `--instance-termination-action=DELETE`.
  - On AWS: `shutdown -h +N` with terminate-on-shutdown.
- **Spot interruptions.** After a run, `plan` re-emits the missing job ids. The
  job file is already the unit of work, so this costs one diff.
- **Quotas are the real gate.** New GCP projects and AWS accounts start with
  small CPU and Spot quotas. Request about 128 vCPUs before the first run.
- **Consistency rule.** Use one machine type per experiment, and run both arms
  of a pair on the same worker back to back. Arms that ran on different CPUs
  would differ under the wall-clock timeouts. (This is a design note to fold
  in later, not a change made now.)
- **Effort.** Roughly a day for a first working launch-and-collect script,
  then occasional upkeep: quotas, image updates, a forgotten-instance check.
- **Secrets.** A cloud API credential and a bucket write key in
  `secrets.enc.yaml`. Workers need nothing else.

## Spot burst: what is involved (GCP T2D)

### Cheap if built into phases 3 and 4, annoying to retrofit

- **Run both arms of a pair inside one job.** An interruption then loses
  both arms of the pair, never one, and both arms always share hardware.
- **Make jobs idempotent.**
  - Write each game's output under its job id: first to `.part`, then rename.
  - A worker skips any job whose output already exists.
  - `plan --missing` diffs `jobs.jsonl` against the collected results and
    writes a new job file.
- **Handle preemption signals.** GCP gives about 30 s of notice, AWS
  2 minutes. On SIGTERM, flush the finished games and exit, losing at most
  the one game in flight.
- **Make the output target pluggable:** a local directory or a bucket
  prefix. Upload every few games, not only at the end.
- **Record the host in `games`:** machine type and CPU model. One experiment
  runs entirely in one place.

### GCP setup, once

- **Project and billing.**
  - Create a project with a billing account.
  - Set a budget alert (for example $25/mo, alerts at 50/90/100%). An
    alert does not cap spend.
- **Quota.** Request a Spot CPU quota for T2D in one region, about 128.
  New projects can wait a day or be refused at first.
- **Network.** Use a VPC subnet with Private Google Access. VMs get no
  external IP, no inbound ports and no NAT, yet still reach GCS and
  Artifact Registry.
- **Image registry.** Push the worker image to Artifact Registry in the same
  project rather than GHCR. VMs pull with their service account, so no token
  is needed, and the Forge (GPL-3) binaries are not published.
- **Bucket.** Use one GCS bucket with a lifecycle rule that deletes objects
  after 30 days. Results are archived at home.
- **Two service accounts.**
  - The worker account gets object write on the bucket and registry read.
  - The launcher account gets instance admin. A Mac-only launcher can use
    `gcloud auth login` instead. If CT 110 runs the launcher, its key goes in
    deck-tuner's `secrets.enc.yaml`.

### Per run: a `burst` script (launch, wait, collect)

1. **Shard.** Split `jobs.jsonl` into N shards and upload them.
2. **Launch.** Run `gcloud compute instances bulk insert` with:
   - `--provisioning-model=SPOT`
   - `--instance-termination-action=DELETE`
   - `--max-run-duration` set as the runaway guard
   - a label `deck-tuner-run=<exp>`
   - a Container-Optimized OS startup script that runs the image with its
     shard index
   - machine type t2d-standard-32 or -60 (4 GB per core, ample for one JVM per
     core)
3. **Run.** Inside the VM, one JVM per core works through the shard and
   uploads as it goes.
4. **Collect and delete.**
   - `gcloud storage rsync` the events home.
   - Delete every instance with the run label. A guest shutdown only stops
     a VM, so deletion has to be explicit.
   - Run `reduce`.
5. **Fill gaps.** Run `plan --missing` and relaunch for any gaps, on Spot or
   on demand.

Static shards are enough at 10,000 games. Dynamic claiming (one GCS object
per job, created with `ifGenerationMatch=0` as a lock) balances load better.
It is not needed for a first version.

### Effort and ongoing cost

- **Build effort.**
  - The image takes about half a day, and the homelab workers need it anyway.
  - Idempotency and upload take about half a day, inside phases 3 and 4.
  - The launcher and GCP setup take about half a day, plus the wait for quota.
- **Ongoing work.**
  - Rebuild the image when the Forge pin changes.
  - Check for orphaned instances:
    `gcloud compute instances list --filter=labels.deck-tuner-run:*`.
- **Costs beyond compute are pennies.** About an hour of a 10–20 GB disk per
  VM, a few GB in GCS, a few hundred MB of egress, and Artifact Registry
  storage.

### AWS differences

- Preemption notice is 2 minutes.
- `InstanceInitiatedShutdownBehavior=terminate` lets a VM delete itself
  cleanly when its shard is done.
- Use an S3 gateway endpoint (free) and ECR in place of Private Google Access
  and Artifact Registry.
- Grant permissions with an IAM instance profile.
- The structure is otherwise the same.

## Where Cloudflare does fit

Not as a game runner. It could host the reports: `report.md` or a small
results viewer on Pages behind Access, with R2 as a zero-egress archive for
event files. None of that is needed while the tool is CLI-only.

## Suggested order

1. Phase 1 on the homelab, or the Mac for the first smoke test. Record seconds
   per game, and the A-vs-A mismatch rate both idle and under normal load.
2. If the time is 60 s or less and mismatches stay under 1%, run on the
   homelab and set up pinned worker CTs as a homelab cluster task.
3. If it is slower, or mismatches appear only under load, add GCP T2D Spot as a
   burst target behind the same image and job file. Keep the homelab for
   500-game screens and development.

## Sources

- Hetzner price adjustment, effective 2026-06-15: https://docs.hetzner.com/general/infrastructure-and-availability/price-adjustment/
- CCX per-vCPU after the increase: https://wz-it.com/en/blog/hetzner-price-increase-june-2026-cpx-ccx-alternatives/ and https://northflank.com/blog/hetzner-cloud-server-price-increases
- AX42 price: https://hackceleration.com/labs/pricing-index/dedicated-server-pricing (the official page showed two conflicting figures, €97.30 and €187.30)
- Cloudflare Containers pricing and limits: https://developers.cloudflare.com/containers/platform/pricing/ and https://developers.cloudflare.com/containers/platform/limits/
- AWS c7a Spot: https://www.doit.com/compute/spot/us-east-1/c7a.16xlarge and https://calculator.holori.com/aws/ec2/c7a.xlarge/us-east-1
- GCP Spot (T2D, C4D): https://cloud.google.com/spot-vms/pricing and https://calculator.holori.com/gcp/vm/t2d-standard-2/us-central1
- Homelab node memory and load: read live from the three nodes on 2026-12-12.
