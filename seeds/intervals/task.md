# 구간 병합 (Merge intervals)

닫힌 정수 구간 `[Start, End]` 목록을 다루는 함수를 구현하라.

- `Merge(in []Interval) ([]Interval, error)`: 겹치거나 맞닿은(`[1,3]`과 `[3,5]`) 구간을 합쳐 시작점 오름차순으로 반환한다. 입력 슬라이스는 변경하지 않는다. 빈 입력은 빈 슬라이스(nil 아님)를 반환한다. `Start > End`인 구간이 있으면 `ErrInvalid`. 길이 0인 점 구간(`[4,4]`)은 유효하다.
- `Insert(merged []Interval, iv Interval) ([]Interval, error)`: 구간 하나를 추가한 뒤 병합 결과를 반환한다.
- `Covers(merged []Interval, x int) bool`: 병합된 목록에서 `x`가 어떤 구간에 포함되는지 이진 탐색으로 판정한다. 양 끝점은 포함이다.
