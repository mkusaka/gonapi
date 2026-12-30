// Compile after building examples/advanced into dist-advanced.
import {
  Accumulator, Label, big, echoArray, list, snapshot, sum, view, type User
} from '../dist-advanced/index.js'

const data = new Uint8Array([1, 2, 3])
const user: User = { labels: ['one'], maybe: null, attributes: { key: data } }
const records: User[] = list([user, { ...user, maybe: 1, yes: false }])
const exact: bigint = big(2n ** 61n)
const total: number = sum(1, 2, 3)
const pair: Float32Array[] = echoArray([new Float32Array(2), new Float32Array(0)])
const copy: Uint8Array = view(data)
const task: Promise<Uint8Array> = snapshot(data, { signal: new AbortController().signal })
const amount: Promise<number> = new Accumulator(2).increment(40)
const title: string = new Label('title').text()

// @ts-expect-error int64 must preserve precision
big(2 ** 61)
// @ts-expect-error optional boolean still rejects strings
list([{ ...user, yes: 'true' }])
// @ts-expect-error nullable does not mean optional
list([{ labels: [], attributes: {} }])
// @ts-expect-error wrong typed array element type
echoArray([new Int16Array(2), new Float32Array(1)])
// @ts-expect-error variadic arguments must be numbers
sum(1, '2')
// @ts-expect-error signal is an AbortSignal
snapshot(data, { signal: true })
// @ts-expect-error asynchronous method
const immediate: number = new Accumulator(2).increment(40)
