//go:build !release

package platform

// ReleaseBuild is true only when built with `-tags release`. A plain go build, go test and mygo dev are never release
// builds, so ResolveIdentityFromEnvironment(…, ReleaseBuild) resolves to a development identity there.
const ReleaseBuild = false
