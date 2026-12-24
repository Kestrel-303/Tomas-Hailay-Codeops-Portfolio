package shop

// Store keeps items.
type Store interface {
	Get(id string) (string, error)
	Put(id, v string) error
}

type unexported interface{ x() }
