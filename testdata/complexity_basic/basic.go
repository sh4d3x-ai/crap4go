package complexity_basic

func Plain() {}

func Branch(a, b bool, xs []int) int {
	n := 0
	if a && b {
		n++
	}
	for range xs {
		n++
	}
	switch n {
	case 1:
		n++
	case 2:
		n += 2
	default:
		n = 0
	}
	return n
}

type Box[T any] struct{}

func (*Box[T]) Run(ok bool) {
	_ = func() {
		if ok || !ok {
			return
		}
	}
}

var callback = func(x bool) {
	if x {
		return
	}
}
