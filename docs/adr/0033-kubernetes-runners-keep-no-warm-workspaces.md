# 0033: Kubernetes runners keep no warm workspaces

*   **Status:** Accepted
*   **Date:** 2026-12-23
*   **Issue:** [#677](https://github.com/LeonBerner/jidoka/issues/677)

## Context

A runner can keep a warm workspace of a project and start each run from a copy of it. The Jobs of a Kubernetes
runner run on any node, and the runner shares no disk with them. So a Kubernetes runner once kept its warm
workspaces as images in a registry of the operator. This only made the start of a run faster, and it
needed all of this:

- A second kind of Job, with three containers of its own, cloned the repository and ran the setup.
- A second kind of registration with the egress proxy gave the clone a password that its setup must
  never see ([ADR 0028](0028-a-kubernetes-runner-registers-each-run-with-the-clusters-proxy.md)).
- The runner needed push access to a registry, and a registry library with its dependencies.
- Whoever could push to that registry chose what the runs of a project start from.

The local and Docker runners do the same work with one store on their own disk.

## Decision

- **A Kubernetes runner keeps no warm workspace.** Each of its runs starts with an empty workspace.
- **The setting fails at the start.** A Kubernetes runner with `warm_workspaces: true` does not start,
  and the error says that it does not support the setting. A setting with no effect would hide that
  runs start cold.
- **The runner registers only runs with the egress proxy**, one at a time. Each registration still
  comes before the run's Job, and the runner still removes it after the Job is gone.
- **Local and Docker runners keep their warm workspaces**, with no change.
- **`kubernetes.volume_size` stays**, because it limits the volumes of each run.

## Alternatives

- **Keep the images.** The start of a run is faster. But each change to the runner, to the proxy or to
  the run request must then also work for the build.
- **A volume for each project.** It needs a storage class that many nodes can mount at once, or volume
  clones, and many clusters have neither.
- **The runner streams its own copy into every Pod.** It needs no registry, but each run would send the
  whole workspace through the Kubernetes API server.
- **An image volume.** It mounts an image and does not run it. It needs a recent Kubernetes, and support in
  the container runtime under gVisor. The cost of the images stays.

## Consequences

- A run on Kubernetes clones its repository and installs its dependencies each time.
- A team that needs a fast start can use a Docker runner.
- The runner needs no access to a registry. Only the nodes pull the runner image.
- Images that an older runner pushed stay in the registry until a person deletes them.
