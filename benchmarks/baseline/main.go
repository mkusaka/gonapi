package main

import (
	"bytes"

	"github.com/mkusaka/gonapi/examples/basic"
	"github.com/napi-bindings/napi-go/napi"
)

func main() {}
func init() {
	napi.Export("noop", napi.Proc0(basic.Noop))
	napi.Export("doubleAsync", napi.Async1(basic.DoubleAsync))
	napi.Export("add", napi.Func2(basic.Add))
	napi.Export("echo", napi.Func1(basic.Echo))
	napi.Export("copyBytes", napi.Func1(func(input []byte) []byte { return basic.CopyBytes(bytes.Clone(input)) }))
	napi.Export("copyView", napi.Func1(basic.CopyBytes))
	napi.Export("read", napi.Func1(basic.Read))
	napi.Export("makeUser", napi.Func1(basic.MakeUser))
	napi.Export("readMany", napi.Func1(basic.ReadMany))
	napi.Export("makeMany", napi.Func1(basic.MakeMany))
	napi.Export("xorBytes", napi.Func1(func(input []byte) []byte { return basic.XorBytes(bytes.Clone(input)) }))
	napi.Export("xorInPlace", napi.Proc1(func(input []byte) { basic.XorBytes(input) }))
}
