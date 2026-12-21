package e2e

func Plain() int {
	return 1
}

func Branch(flag bool) int {
	if flag {
		return 2
	}
	return 1
}
