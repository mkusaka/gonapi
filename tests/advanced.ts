// Compile after building examples/advanced into dist-advanced.
import {
  Accumulator, Label, big, echoArray, list, snapshot, sum, view, named, rect, shiftDate, tuple, factory, alias, readBoth, hold, $gonapi, type User, type UserResult
} from '../dist-advanced/index.js'

const data = new Uint8Array([1, 2, 3])
const user: User = { labels: ['one'], maybe: null, attributes: { key: data } }
const records: UserResult[] = list([user, { ...user, maybe: 1, yes: false }])
const outputFlag: boolean = records[0].yes
const outputBytes: import('node:buffer').Buffer = records[0].attributes.key
const namedResult: [string, string[], Record<string, number>, import('node:buffer').Buffer] = named('id', ['a', 'b'], {}, data)
const area = rect({ min: { x: 1, y: 2 }, max: { x: 3, y: 4 } })
const date: Date = shiftDate(new Date(), 1000000n)
const values: Promise<[number, string]> = tuple(42)
const made: Accumulator | null = factory(1)
const maybeAlias: Accumulator | null = alias(made)
const held: Promise<Accumulator | null> = hold(maybeAlias)
const both: number = readBoth(maybeAlias, null)
maybeAlias?.dispose()
$gonapi.configure({ maxPending: 32, maxConcurrency: 4, maxInputBytes: 1024 * 1024 })
const admitted: bigint = $gonapi.stats().admitted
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
// @ts-expect-error Duration requires exact nanoseconds
shiftDate(new Date(), 1000000)
// @ts-expect-error invalid foreign record
rect({ min: { x: 1, y: 'bad' }, max: { x: 3, y: 4 } })
// @ts-expect-error input records need not contain every output field
const missingOutput: UserResult = user
// @ts-expect-error wrong class
alias(new Label('wrong'))

// Callbacks receive projected output data and produce projected input data.
import { apply, applyRecord } from '../dist-advanced/index.js'
const applied: number = apply(4, x => x + 1)
const resultRecord: UserResult = applyRecord(user, u => {
  const bytes: import('node:buffer').Buffer = u.attributes.key
  const enabled: boolean = u.yes
  return { ...u, attributes: { key: data } }
})
// @ts-expect-error callback result must be a number
apply(4, x => String(x))
// @ts-expect-error callback cannot return a promise
apply(4, async x => x)
import { Events } from '../dist-advanced/index.js'
import { iterate } from '../dist-advanced/stream.cjs'
const source = new Events(4)
const sender = source.sender()
const stream: AsyncIterableIterator<string> = iterate(source, { signal: new AbortController().signal })
const accepted: boolean | undefined = sender?.send('first')
