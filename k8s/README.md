# Kubernetes deployment

Run a single Booksing replica with the Recreate strategy. The sample mounts `/var/lib/booksing` on the node at `/data`. Ensure the pod always uses the same durable storage, or replace the host path with a persistent volume. Persist the Meilisearch data separately.

## Choose a manifest source

- Kustomize uses `deployment.yaml`, `kustomization.yaml` and `booksing.env`. Preview the output with `kubectl kustomize k8s` from the repository root. The example uses the `booksing` namespace.
- The Pulumi Node.js program in `index.ts` renders resources into `rendered` through the Kubernetes provider. Install the dependencies with Bun, select a Pulumi stack and review `pulumi preview` from this directory. The checked-in YAML illustrates the layout in the default namespace.

Review the image registry and tag, resource quotas, HTTP bind address, service ports, Meilisearch address, upload limits, language allowlist and optional webhook before deployment. Both services target port 7133. Only enable the Tailscale service when that load balancer is configured. Keep credentials and private webhook destinations in a Kubernetes Secret supplied to the container.

The app needs separate inbox, library and failure directories under the mounted volume. Use a filesystem that supports hard links. Preserve `/data/books/.booksing-scan.json` across pod replacements. Read the [upgrade and recovery instructions](../docs/server.md#upgrade-and-recovery) before changing an existing installation.
