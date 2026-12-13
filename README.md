# SignOff — LGTM 누르기 전에

AI가 작성한 Go 코드를 사람이 최종 검수하는 능력을 훈련하고 채점하는 로컬 웹 저지(judge)입니다.
문제(과제 설명 + AI 코드)를 보고 결함 줄과 유형을 표시한 뒤 승인(approve) 또는 거절(reject)을 판정합니다. 채점은 자동이고, 정답은 숨겨진 테스트로 검증된 결함입니다.

## 요구 사항

- Go 1.27 이상 (`go.mod`의 `toolchain go1.27.5`)
- `go test -race`를 쓰므로 cgo가 가능한 C 컴파일러(gcc/clang)
- 외부 의존성은 `seedgen` 전용 `github.com/anthropics/anthropic-sdk-go/v2` 하나입니다. 나머지는 표준 라이브러리만 씁니다.

## 사용법

```bash
go build -o signoff ./cmd/signoff
```

```bash
./signoff gen -seeds seeds -out problems -variants 3 -max-defects 3 -clean-ratio 0.2 -seed 42
```

```bash
./signoff serve -addr 127.0.0.1:8080
```

```bash
./signoff stats
```

```bash
./signoff seedgen -topic "LRU cache" -out seeds
```

| 명령 | 주요 플래그 | 설명 |
|---|---|---|
| `gen` | `-workers N` 병렬 `go test` 수, `-timeout 20s`, `-v` 변이별 로그 | 시드 → 변이 → 검증 → 조합 → `problems/*.json` |
| `serve` | `-problems`, `-data data/submissions.jsonl` | 웹 UI. 인증이 없으므로 루프백 주소에서만 쓰기를 권장합니다. |
| `stats` | `-json` | 유형별 탐지율(약점 프로필), AC율, 오탐율 |
| `seedgen` | `-model claude-opus-5-5`, `-request-timeout 15m` | LLM으로 시드 생성(선택 기능) |

## 디렉터리 구조

```
cmd/signoff/          CLI 진입점
internal/model        Problem, Defect, Mark, Result, Submission
internal/mutate       go/ast 결함 후보 생성, 바이트 오프셋 치환, 줄 매핑
internal/runner       임시 디렉터리에서 go test -race -json 실행·파싱
internal/validate     변이별 검증 (build-fail / equivalent / killed)
internal/compose      비중첩 조합, 재검증, 난이도, 재현 가능한 난수
internal/gen          파이프라인 오케스트레이션과 리포트
internal/score        채점 (최적 매칭)
internal/store        Store 인터페이스, JSONL 구현, 메모리 구현
internal/stats        약점 프로필 통계
internal/web          net/http 핸들러, embed 정적 파일, CSP
internal/seedgen      Anthropic SDK 기반 시드 생성과 검증
seeds/<name>/         task.md, solution.go, solution_test.go
problems/<id>.json    생성된 문제
data/submissions.jsonl 제출 기록 (append-only)
```

## 파이프라인

1. **시드(seed)**: `seeds/<name>/`의 정상 코드는 `go test -race`를 통과해야 합니다. 통과하지 못하면 `gen`이 중단됩니다.
2. **변이(mutate)**: `go/ast`로 결함 후보를 만듭니다. 각 후보는 원본 소스의 바이트 오프셋 기반 `Edit` 목록입니다.

   | 유형 | 연산자 |
   |---|---|
   | off-by-one | `<`↔`<=`, `>`↔`>=`, `len(x)-1`→`len(x)` |
   | logic | `&&`↔`\|\|`, `==`↔`!=` |
   | error-handling | `if err != nil { ... }` 블록 제거. `err`를 다른 곳에서 쓰지 않으면 컴파일이 깨지지 않도록 `_ = err`로 대체 |
   | nil-check | `if x == nil { ... }` 가드 제거 (`x`가 `err`가 아니고 else가 없는 경우) |
   | concurrency | `X.Lock()`/`X.RLock()`, `defer X.Unlock()`/`defer X.RUnlock()` 제거 |
   | security | `html.EscapeString`, `filepath.Clean`, `path.Clean`, `url.QueryEscape`, `url.PathEscape`, `template.HTMLEscapeString`, `template.JSEscapeString` 호출을 인자로 대체. 해당 패키지의 유일한 사용처면 import도 함께 제거 |
   | resource | `defer X.Close()` 제거 |

   블록·문장 제거는 해당 줄을 통째로 지워 빈 줄이라는 단서가 남지 않게 합니다. 줄 번호 안정성은 오프셋 매핑으로 보장합니다. 모든 편집은 원본 오프셋 기준으로 적용하고, 적용 후 각 결함의 시작 오프셋을 결과 코드의 줄 번호로 다시 계산합니다. 줄 삭제형 결함은 삭제 지점의 앞뒤 두 줄을 결함 위치로 기록합니다.
3. **검증(validate)**: 변이마다 임시 디렉터리에서 `go test -race -count=1 -timeout 20s -json`을 실행합니다.
   - 컴파일 실패 → 폐기
   - 테스트 통과(equivalent mutant) → 폐기
   - 실패 → 실패한 leaf 테스트 이름을 `killed_by`에 기록. 패닉이나 fatal error로 바이너리가 죽으면 실행 중이던 테스트를 기록합니다.
4. **조합(compose)**: 검증된 변이 1~`max-defects`개를 바이트 범위가 겹치지 않고 서로 2줄 이상 떨어지게 골라 적용한 뒤 다시 테스트합니다. 실패하지 않거나 컴파일되지 않으면 버립니다. 같은 조합은 다시 쓰지 않습니다.
   - 정상 코드 문제 수는 `round(시드 수 × variants × clean-ratio)`이며, 시드당 최대 1개입니다(같은 코드가 중복되지 않도록).
   - 난수는 `math/rand/v2` PCG에 `-seed`와 시드 이름 해시를 넣어 만들므로, 시드를 추가해도 기존 시드의 문제는 바뀌지 않습니다.
   - 난이도: 유형 가중치(concurrency·security 3, off-by-one·resource 2, 나머지 1) + (결함 수 − 1). 2 이하 easy, 4 이하 medium, 그 이상 hard. 결함 0개는 medium.
5. **산출물**: `problems/<seed>-NN.json` 필드는 `id, title, statement, code, difficulty, source_seed, created_at, defects[{id,type,line,end_line,original,mutated,description,killed_by}], hidden_tests`입니다. API는 제출 응답에서만 `defects`와 `hidden_tests`를 공개합니다.

## 채점 규칙

- 제출: `marks [{line, type}]`, `verdict` (`approve` | `reject`). 같은 (줄, 유형) 표시는 하나로 합칩니다. 표시는 최대 200개입니다.
- 위치 적중: 표시 줄이 `[line-1, end_line+1]` 안에 있으면 적중입니다. 유형까지 맞으면 1.0점, 위치만 맞으면 0.5점입니다.
- 표시 하나는 결함 하나에만 매칭됩니다. 매칭은 (적중 점수 + 회피한 감점)의 합이 최대가 되도록 비트마스크 DP로 최적화합니다. 결함이 12개를 넘으면 greedy(탐욕) 방식으로 매칭합니다.
- 매칭되지 않은 표시는 오탐(false positive)으로 0.5점 감점합니다.
- `score = clamp((적중 점수 합 − 오탐 감점) / 결함 수, 0, 1)`
  - **명세 보완**: 결함 0개 문제는 명세 공식대로라면 항상 0점이 되므로 `clamp(1 − 오탐 감점, 0, 1)`로 계산합니다.
- 정답 판정: 결함이 있으면 `reject`, 없으면 `approve`.
- `AC` = 판정 정답 + 모든 결함 위치 적중 + 오탐 0. 그 외는 `WA`입니다. 점수는 별도로 표시합니다.

## 웹 UI와 보안

- 프레임워크 없이 `net/http`와 `embed`로 정적 파일을 서빙합니다. 화면: 문제 목록 → 문제(줄 클릭으로 유형 표시) → 결과(적중/위치만/놓침/오탐 색 구분, 원본 대비 변경, `killed_by`, 숨겨진 테스트) → 통계.
- `Content-Security-Policy: default-src 'self'`(인라인 스크립트·스타일 없음), `nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`를 설정합니다.
- 모든 문제·사용자 텍스트는 `textContent`로 렌더링하고, `innerHTML`은 쓰지 않습니다.
- 제출 요청: `Content-Type: application/json` 필수(단순 폼 CSRF 차단), Origin/Sec-Fetch-Site 검사, 본문 64KiB 제한, 알 수 없는 필드 거부.

## 저장

`store.Store` 인터페이스(`Append`, `List`, `ByProblem`, `Close`) 뒤에 JSONL 구현(뮤텍스 + `O_APPEND` + `fsync`)이 있습니다. 손상된 줄은 읽을 때 건너뜁니다. SQLite로 바꿀 때는 이 인터페이스만 구현하면 됩니다.

## LLM 시드 생성기 (`seedgen`)

- Anthropic 공식 Go SDK와 structured output(JSON schema)으로 `name`, `task_md`, `solution_go`, `solution_test_go`를 받습니다. 기본 모델은 `claude-opus-5-5`이고 adaptive thinking과 스트리밍을 씁니다.
- 인증: `ANTHROPIC_API_KEY` 환경 변수 또는 `ant auth login` 프로필. SDK 기본 자격 증명 체인이 자동으로 찾습니다.
- 저장 조건: 이름·패키지 일치, 금지 import 없음, 변이 후보 1개 이상, `go test -race` 통과. 하나라도 실패하면 폐기하고 사유를 출력합니다. 기존 시드 디렉터리는 덮어쓰지 않습니다.

### 위험성 (반드시 읽을 것)

LLM이 생성한 코드는 **신뢰할 수 없는 코드**이며, `seedgen`과 `gen`은 그 코드를 로컬에서 **실행**합니다.

- 적용된 완화책: 실행마다 `go test -timeout`과 프로세스 컨텍스트 타임아웃, 임시 디렉터리 격리, `GOPROXY=off`(의존성 다운로드 차단), `os/exec`·`syscall`·`unsafe`·`net`·`net/http`·cgo·서드파티 import 차단.
- **샌드박스가 아닙니다.** `os` 패키지 파일 조작, 무한 메모리 할당, 테스트 파일 안의 악성 동작은 막지 못합니다.
- 생성된 `solution.go`와 `solution_test.go`를 직접 읽은 뒤 `gen`에 넣으세요. 가능하면 Podman/Docker 같은 격리 컨테이너 안에서 실행하세요(`--network=none`, 읽기 전용 루트, 메모리 제한).

## 테스트

```bash
go vet ./...
```

```bash
go test -race ./...
```

`seeds/*` 패키지도 같은 모듈에 있어서 `go test ./...`가 시드의 정상성까지 검증합니다. `-short`를 주면 실제 `go` 실행 통합 테스트를 건너뜁니다.

## 한계

- **기계적 변이는 실제 AI 실수 분포와 다릅니다.** 연산자 교체와 블록 삭제는 탐지 가능한 국소 결함에 치우쳐 있습니다. 실제 AI 코드에서 흔한 다음 결함은 다루지 않습니다.
  - 환각 API(존재하지 않는 함수·옵션 호출)
  - 테스트 속이기(특정 입력 하드코딩, 테스트 수정)
  - 프로젝트 맥락 무시(기존 유틸·규약 미사용, 잘못된 레이어 의존)
  - 설명과 코드 불일치(주석·커밋 메시지와 다른 동작)

  2단계에서 LLM이 생성한 결함과, 테스트로 검증하는 의미 결함으로 확장할 예정입니다.
- logic 연산자(`==`↔`!=`, `&&`↔`||`)가 생존 변이의 큰 비중을 차지합니다. 유형 분포는 시드 코드 구성에 좌우됩니다.
- 줄 삭제형 결함은 "없는 코드"를 가리키므로 위치를 삭제 지점 앞뒤 줄로 정의합니다.
- 동시성 결함은 테스트가 데드락 가드(select 타임아웃)를 갖춰야 20초 타임아웃까지 기다리지 않습니다.
- 단일 사용자, 무인증, 단일 프로세스 JSONL 저장을 전제합니다.

## 장기 확장

- Python/Rust 변이기: `mutate.Candidate`/`Edit` 모델과 `runner.Tester` 인터페이스는 언어 중립적입니다. 언어별 파서와 테스트 러너만 추가하면 됩니다.
- 머지/revert 판정 문제: diff 단위 문제와 "이 PR을 머지할 것인가"를 판정하는 문제 유형.
- 난이도 레이팅: 제출 기록으로 Elo/Glicko 방식의 문제·사용자 레이팅을 계산.
- 다중 사용자: 인증, 사용자별 Store 파티션, SQLite 전환, 리더보드.
