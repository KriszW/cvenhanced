package cvdoc

// Photo is a CV photo to render: the bytes the candidate module stored (JPEG after re-encoding).
type Photo struct {
	ContentType string
	Data        []byte
}
