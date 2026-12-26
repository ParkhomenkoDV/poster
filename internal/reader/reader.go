package reader

type Reader struct {
	Dir string
}

func New() *Reader {
	return &Reader{}
}
