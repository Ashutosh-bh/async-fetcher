package async

// ToPtr converts non pointer value to pointer
func ToPtr[T any](v T) *T {
	return &v
}
