package csv

import (
	"encoding/csv"
	"strings"
)

//napi:export
func Parse(data string) ([][]string, error) { return csv.NewReader(strings.NewReader(data)).ReadAll() }
