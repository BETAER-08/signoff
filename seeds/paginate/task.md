# 페이지네이션 함수

슬라이스를 페이지 단위로 자르는 제네릭 함수 `Paginate(items, page, size)`를 구현하라.

- `page`는 1부터 시작한다. `page < 1`이면 `ErrInvalidPage`.
- `size`는 1 이상 `MaxSize`(100) 이하여야 한다. 아니면 `ErrInvalidSize`.
- 결과 `Page`는 해당 페이지 항목의 복사본(`Items`, 원본과 메모리를 공유하지 않음), `Page`, `Size`, `Total`(전체 항목 수), `TotalPages`(올림), `HasPrev`, `HasNext`를 담는다.
- 범위를 벗어난 페이지는 에러가 아니라 빈 `Items`를 반환하고 `HasNext`는 false다. `HasPrev`는 항목이 하나 이상 있고 `page > 1`일 때만 true다.
- `Last(items, size)`: 마지막 페이지를 반환한다. 항목이 없으면 1페이지를 반환한다.
- `(Page).Range()`: 화면 표시용 1-based 항목 번호 범위(예: 11, 20)를 반환하고, 항목이 없으면 (0, 0)이다.
