# murmur/api

The API of [murmur](https://github.com/luminyra/murmur): the protobuf definitions in [proto/murmur/v1](proto/murmur/v1) and [proto/murmur/admin/v1](proto/murmur/admin/v1) and their Go, gRPC and trans bindings in `gen/go`.

| File | What it holds |
|---|---|
| `feed.proto` | `FeedService`, for signed-in users, behind a gateway |
| `backend.proto` | `BackendService`, for an app's backend with its key, never behind a gateway |
| `admin/v1/admin.proto` | `AdminService`, for the operators of murmur's web console |
| `resources.proto` | What they speak of: posts, comments, reactions, reports, audiences and the outcomes of revisions |

```sh
go get github.com/luminyra/murmur/api
```

```go
import murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
```

Go backends usually want the [sdk](../sdk/go) instead, which uses these types. The events murmur sends are in the module [murmur/event](../event). Regenerate the Go code with `make generate` in the repository root.

## License

[MIT](../LICENSE)
