package routeinventory

// Bloem's base-stack middleware for native sources on core-access transcode
// nodes (internal/api/bloem_native_node_sources.go). On every route but
// Silo's node source bytes route they pass the request on unchanged. On that
// route SourceBytesMiddleware answers only a Bloem source grant, and
// RefuseNativeSiloSourceGrants only refuses (410) a Silo grant naming a native
// file, each after the same node signature check Silo's route makes
// (nodecontrol.RequireNode); every other request goes to Silo's handler. They
// grant no authorization of their own, so they are infrastructure, as Silo's
// base stack is.
func init() {
	infrastructureMiddleware = append(infrastructureMiddleware,
		"NativeNodeSources.SourceBytesMiddleware", "handlers.RefuseNativeSiloSourceGrants")
}
