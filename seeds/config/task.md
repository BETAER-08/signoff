# key=value 설정 파일 파서

한 줄에 하나씩 `key = value` 형식으로 된 설정을 읽는 파서를 구현하라.

- `Parse(r io.Reader) (*Config, error)`: `r`가 nil이면 `ErrNilReader`. 빈 줄과 `#`으로 시작하는 줄은 무시한다. 키와 값의 앞뒤 공백은 제거한다. `=`가 없거나 키가 비어 있으면 `ErrSyntax`(줄 번호 포함), 같은 키가 다시 나오면 `ErrDuplicate`. 읽기 중 발생한 I/O 에러는 감싸서 반환한다.
- `Load(open Opener, name string) (*Config, error)`: `open`이 nil이면 `ErrNilReader`. 열기 실패는 원래 에러를 감싸 반환하고, 연 파일은 반드시 닫는다.
- `Get(key)`: 없거나 `Config`가 nil이면 `ErrNotFound`를 감싼 에러.
- `Int(key)`, `Bool(key)`: 값을 변환한다. 키가 없으면 `ErrNotFound`, 변환 실패는 별도 에러.
- `IntRange(key, min, max)`: `min`과 `max`를 포함하는 범위를 벗어나면 `ErrRange`.
- `Keys()`: 파일에 나온 순서대로 키 목록의 복사본을 반환한다.
