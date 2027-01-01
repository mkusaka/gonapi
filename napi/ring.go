package napi

// ringIndex computes (head + offset) mod capacity without overflowing int,
// even for a ring of zero-sized values with a very large capacity.
/*@
requires 0 < capacity && 0 <= head && head < capacity && 0 <= offset && offset < capacity
ensures 0 <= index && index < capacity
ensures offset < capacity-head ==> index == head + offset
ensures offset >= capacity-head ==> index == offset - (capacity-head)
decreases
@*/
func ringIndex(head, offset, capacity int) (index int) {
	if offset >= capacity-head {
		return offset - (capacity - head)
	}
	return head + offset
}
