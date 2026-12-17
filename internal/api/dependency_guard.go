package api

func requireNonNilDependency[T any](constructorName, dependencyName string, dependency *T) {
	if dependency != nil {
		return
	}
	panic(dependencyPanicMessage(constructorName, dependencyName))
}

func dependencyPanicMessage(constructorName, dependencyName string) string {
	return "api: " + constructorName + " requires a non-nil " + dependencyName
}
