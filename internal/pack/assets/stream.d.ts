export interface NativeStreamReader<T> {
  next(options?: { signal?: AbortSignal }): Promise<[T, boolean]>
  stop(): void
  dispose(): void
}

export function iterate<T>(reader: NativeStreamReader<T>, options?: { signal?: AbortSignal }): AsyncIterableIterator<T>
