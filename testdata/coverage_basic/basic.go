package fixture

func Plain() {
	println("plain")
}

func Branch(x bool) int {
	if x {
		return 1
	}
	return 0
}

func Empty() {}
