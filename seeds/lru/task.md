# 동시성 안전 LRU 캐시

여러 goroutine에서 동시에 사용할 수 있는 문자열 키 / 정수 값 LRU(Least Recently Used) 캐시를 구현하라.

- `New(capacity int) (*Cache, error)`: 용량이 1 미만이면 `ErrCapacity`를 반환한다.
- `Get(key) (int, bool)`: 값을 반환하고 해당 키를 가장 최근 사용으로 갱신한다. 적중/미스 횟수를 집계한다.
- `Put(key, value) (evicted string, ok bool)`: 기존 키는 값만 갱신하고 최근 사용으로 옮긴다. 새 키를 넣어 용량을 초과하면 가장 오래 사용되지 않은 키를 제거하고 그 키와 `true`를 반환한다. 용량과 같아질 때까지는 제거하지 않는다.
- `Len()`, `Keys()`(최근 사용 순), `Oldest()`(가장 오래된 키, 비어 있으면 `false`), `Stats()`(hits, misses), `HitRate()`(조회가 없으면 0).
- 모든 메서드는 `go test -race` 에서 데이터 경합이 없어야 한다.
