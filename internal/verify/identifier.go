// Package verify holds executable Go rules with Gobra contracts.
package verify

// IsIdentStart permits the initial bytes in gonapi's ASCII identifier subset.
/*@
ensures ok == (b == 36 || b == 95 || (65 <= b && b <= 90) || (97 <= b && b <= 122))
ensures ok ==> (b != 0 && b < 128 && !(48 <= b && b <= 57))
decreases
@*/
func IsIdentStart(b byte) (ok bool) {
	return b == '$' || b == '_' || ('A' <= b && b <= 'Z') || ('a' <= b && b <= 'z')
}

// IsIdentContinue also permits decimal digits after the first byte.
/*@
ensures ok == (b == 36 || b == 95 || (65 <= b && b <= 90) || (97 <= b && b <= 122) || (48 <= b && b <= 57))
ensures ok ==> (b != 0 && b < 128)
decreases
@*/
func IsIdentContinue(b byte) (ok bool) {
	return ('0' <= b && b <= '9') || IsIdentStart(b)
}
