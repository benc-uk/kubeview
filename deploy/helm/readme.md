# 🪖 Helm Chart For Kubeview

A Helm chart is provided for easily deploying Kubeview.

[📃 Chart Readme](./kubeview/README.md)

[![Artifact Hub](https://img.shields.io/endpoint?url=https://artifacthub.io/badge/repository/kubeview)](https://artifacthub.io/packages/search?repo=kubeview)

To install the Kubeview Helm chart, you can use the chart repository hosted from GitHub pages, which means no need to clone this repo. Follow the steps below to add the repository:

```
helm repo add kv2 https://code.benco.io/kubeview/deploy/helm
helm repo update
```

> You can use any repo name you like instead of `kv2`, but this is the recommended name for consistency.

Then you can install the chart using the following command:

```
helm install kubeview kv2/kubeview
```

It's _extremely_ unlikely that you will want to use the default values, so you should create a `values.yaml` file with your custom configuration. You can read the [chart readme](./kubeview/README.md) for more information on the available configuration options, or run `helm show values kv2/kubeview` to see the default values.

After creating your `values.yaml` file, you can install the chart with your custom values:

```
helm upgrade my kv2/kubeview \
 --values values.yaml \
 --namespace kubeview \
 --install --create-namespace
```

## Session affinity

The chart enables `sessionAffinity: ClientIP` on the Kubeview Service for all Service types. This keeps requests from the same source IP on the same pod while the affinity is valid, helping SSE connections and API requests reach the same replica.

This only applies to traffic routed through the Service. Ingress and Gateway controllers that route directly to pod IPs need their own session persistence configuration. Proxies or clients sharing a source IP can also cause multiple users to be pinned to the same pod.

For ingress-nginx, add these annotations to your Helm values to enable cookie-based sticky sessions:

```yaml
ingress:
  annotations:
    nginx.ingress.kubernetes.io/affinity: 'cookie'
    nginx.ingress.kubernetes.io/affinity-mode: 'persistent'
    nginx.ingress.kubernetes.io/session-cookie-name: 'kubeview'
    nginx.ingress.kubernetes.io/session-cookie-path: '/'
```

These annotations are specific to ingress-nginx and help keep SSE connections and API requests on the same pod. Other Ingress and Gateway controllers require their own configuration.
