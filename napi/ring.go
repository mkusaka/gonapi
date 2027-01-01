package napi

// ringIndex computes (head + offset) mod capacity without overflowing int,
// even for a ring of zero-sized values with a very large capacity.
/*@
requires 0 < capacity && capacity <= 9223372036854775807 && 0 <= head && head < capacity && 0 <= offset && offset < capacity
ensures 0 <= index && index < capacity
ensures offset < capacity-head ==> index == head + offset
ensures offset >= capacity-head ==> index == offset - (capacity-head)
decreases
@*/
func ringIndex(head, offset, capacity int) (index int) {
	if offset >= capacity-head {
		return offset - (capacity - head)
	}
	// Use subtraction from the known capacity in both branches. Each
	// intermediate value stays between zero and capacity.
	return capacity - (capacity - head - offset)
}
