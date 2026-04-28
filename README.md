# stats-filter-plugin

A Go-based Proxy-WASM plugin for Envoy's `envoy.stat_sinks.wasm_filter` extension.
Built with [tetratelabs/proxy-wasm-go-sdk](https://github.com/tetratelabs/proxy-wasm-go-sdk).

The plugin exercises all seven foreign functions exposed by the stat-sink host:

| # | Foreign Function | When Called |
|---|---|---|
| 1 | `stats_filter_set_global_tags` | Once in `OnPluginStart` |
| 2 | `stats_filter_get_histograms` | Per flush |
| 3 | `stats_filter_get_all_metric_tags` | Per flush |
| 4 | `stats_filter_get_metric_tags` | Per flush (first counter) |
| 5 | `stats_filter_set_name_overrides` | Per flush (if `rename_with_prefix`) |
| 6 | `stats_filter_inject_metrics` | Per flush |
| 7 | `stats_filter_emit` | Per flush (last) |

## Prerequisites

- [Go](https://go.dev/dl/) >= 1.21
- [TinyGo](https://tinygo.org/getting-started/install/) >= 0.28

## Build

```bash
tinygo build -o plugin.wasm -scheduler=none -target=./wasi-envoy.json -buildmode=c-shared .
```

The `wasi-envoy.json` target inherits from `wasi` and sets WASM linear memory
to 2 MB initial / 16 MB max (Envoy can flush thousands of metrics whose
serialized buffer easily exceeds TinyGo's default ~256 KB).

`-buildmode=c-shared` is required — it produces a WASI **reactor** (exports
`_initialize`) instead of a WASI command (exports `_start`). The command
variant calls `proc_exit` after `main()` returns, which is not in
Envoy's V8 WASI allowlist and causes a `restricted_callback` crash.

## Plugin Configuration

The plugin reads JSON configuration from `config.configuration`:

```json
{
  "exclude_prefixes": ["server.compilation", "runtime."],
  "rename_with_prefix": true,
  "global_tags_from_node": true
}
```

| Field | Type | Description |
|---|---|---|
| `exclude_prefixes` | `[]string` | Metric name prefixes to exclude from emission |
| `rename_with_prefix` | `bool` | Prepend `envoy.` to every kept metric name |
| `global_tags_from_node` | `bool` | Read Envoy node metadata and set global tags at startup |

## Envoy Configuration Example

```yaml
admin:
  address:
    socket_address:
      address: 0.0.0.0
      port_value: 9901

stats_sinks:
  - name: envoy.stat_sinks.wasm_filter
    typed_config:
      "@type": type.googleapis.com/envoy.extensions.stat_sinks.wasm.v3.Wasm
      config:
        vm_config:
          runtime: "envoy.wasm.runtime.v8"
          code:
            local:
              filename: "/etc/envoy/plugin.wasm"
        configuration:
          "@type": type.googleapis.com/google.protobuf.StringValue
          value: |
            {
              "exclude_prefixes": ["server.compilation", "runtime."],
              "rename_with_prefix": true,
              "global_tags_from_node": true
            }

static_resources:
  listeners:
    - name: listener_0
      address:
        socket_address:
          address: 0.0.0.0
          port_value: 10000
      filter_chains:
        - filters:
            - name: envoy.filters.network.http_connection_manager
              typed_config:
                "@type": type.googleapis.com/envoy.extensions.filters.network.http_connection_manager.v3.HttpConnectionManager
                stat_prefix: ingress_http
                route_config:
                  name: local_route
                  virtual_hosts:
                    - name: local_service
                      domains: ["*"]
                      routes:
                        - match:
                            prefix: "/"
                          direct_response:
                            status: 200
                            body:
                              inline_string: "OK"
                http_filters:
                  - name: envoy.filters.http.router
                    typed_config:
                      "@type": type.googleapis.com/envoy.extensions.filters.http.router.v3.Router

  clusters: []

node:
  id: "test-node"
  cluster: "test-cluster"
  locality:
    region: "us-east-1"
  metadata:
    datacenter: "dc1"
```
