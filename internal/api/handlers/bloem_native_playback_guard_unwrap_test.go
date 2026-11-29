package handlers

// bloemTestPlaybackFiles returns the test's map resolver under Bloem's native
// storage guard (guardNativePlaybackFiles), which NewPlaybackHandler installs
// around every resolver it is given. Silo's tests read the map back from the
// handler to adjust a file before a start.
func bloemTestPlaybackFiles(files FilePathResolver) mapPlaybackFileResolver {
	switch guarded := files.(type) {
	case nativePlaybackFileBatch:
		files = guarded.FilePathResolver
	case nativePlaybackFiles:
		files = guarded.FilePathResolver
	}
	return files.(mapPlaybackFileResolver)
}
