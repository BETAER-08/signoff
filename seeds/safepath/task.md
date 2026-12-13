# 안전한 경로 결합과 디렉터리 목록 HTML 렌더링

파일 브라우저 백엔드에서 사용자 입력 경로를 다루는 두 함수를 구현하라.

- `Join(base, userPath string) (string, error)`: 사용자 경로를 `base` 디렉터리 아래로 결합한다.
  - `base`가 비어 있거나 `userPath`에 NUL 바이트가 있으면 `ErrInvalidPath`.
  - `..`, 절대 경로, 중복 구분자를 포함한 어떤 입력도 `base` 밖을 가리키면 안 된다. 상위로 벗어나는 입력은 `base` 루트로 고정(clamp)한다. 예: `Join("/srv/data", "../../etc/passwd")` → `/srv/data/etc/passwd`.
  - `base`는 정규화해서 비교한다(`/srv/data/`와 `/srv/./data`는 `/srv/data`와 같다).
  - 결합 결과가 `base` 밖이면 `ErrUnsafePath`를 반환하는 방어 검사를 둔다.
- `RenderListing(title string, entries []Entry) string`: 디렉터리 목록 HTML을 만든다.
  - 제목과 파일 이름은 HTML 이스케이프한다.
  - 링크는 `/files?path=<쿼리 이스케이프된 이름>` 형식이다.
  - 디렉터리는 이름 뒤에 `/`를 붙이고, 파일은 `FormatSize` 크기를 함께 표시한다.
  - 항목이 없으면 `<li>(empty)</li>`를 출력한다.
- `FormatSize(n int64) string`: 1024 미만은 `"<n> B"`, 그 이상은 `"1.5 KiB"`처럼 소수 첫째 자리까지 KiB/MiB/GiB… 단위로 표시한다.
