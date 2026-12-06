---
id: ISSUE-005
status: open
priority: medium
type: feature
created: 2026-10-23
files:
  - .github/workflows/publish-images.yml
  - homelab-infra repository: apps/casita/*-deployment.yaml
---

# Add controlled continuous deployment to the Kubernetes cluster

## Problem

Releases are fully manual: images are published by manually triggering a
workflow, and a release is deployed by editing image tags in the separate
`homelab-infra` repository and applying the manifests. Introduce a deliberate
release and deployment flow so a tested commit reaches production without hand
edits, and the deployed version is observable and can be rolled back.

## Evidence

- Production runs on Kubernetes on an x86 home server behind Cloudflare Tunnel.
  Manifests live in `homelab-infra` (`apps/casita/`); `compose.yml` in this
  repository is only used for local development.
- `.github/workflows/publish-images.yml` runs on `workflow_dispatch` only,
  builds `api`, `notifications`, and `ui` for `linux/amd64`, and pushes
  `ghcr.io/boagliofranco/casita-<component>:sha-<commit>`. It does not run tests
  before publishing.
- The Deployments in `homelab-infra` pin images by those `sha-` tags.
  Neither repository contains deployment automation; how manifests are applied
  today (by hand with `kubectl` is assumed) should be confirmed.
- The cluster is on a home network, so a GitHub-hosted runner cannot assume
  inbound access to the Kubernetes API.
- Both services apply their database migrations on startup
  (`api/migrations`, `notifications/internal/migrations`), so a rollout also
  migrates the schema.

## Expected outcome

A tested commit is built into immutable images, and a clearly identified
release can be deployed to the cluster without hand-editing manifests. The
deployed version is observable and can be rolled back deliberately. Candidate
designs: a pull-based GitOps controller in the cluster (e.g. Argo CD or Flux)
that applies `homelab-infra`, with CI opening a commit or PR that bumps image
tags; or a self-hosted runner in the cluster. The trigger (release tags,
`prod` branch, or manual promotion) is still to be decided.

## Acceptance criteria

- [ ] CI tests the API, notifications service, and UI before publishing images
- [x] Images use immutable commit tags rather than relying on `latest`
- [ ] Release-tag, `prod` branch, and manual-promotion triggers are compared and documented
- [ ] The mechanism by which a release reaches the cluster is threat-modeled
- [ ] Production secrets stay in Infisical/Kubernetes Secrets and are not baked into images
- [ ] Only one production rollout can run at a time
- [ ] Migration failure stops the rollout before the old version is replaced
- [ ] Readiness checks gate the new version before traffic moves to it
- [ ] A documented rollback restores the previous image and accounts for schema compatibility
- [ ] The deployed commit or release is visible without inspecting containers

## Notes

Prefer an incremental rollout: first automate image publishing with tests, then
automate the manifest update, and automate the apply step only after rollback
has been exercised. A pull-based GitOps controller avoids giving CI credentials
to the cluster. A runner with cluster-admin rights is effectively full control
of the cluster and must be treated accordingly.
