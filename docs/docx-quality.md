# DOCX 품질 검증과 승격 기준

추적: #84, 전체 목표 #82. 기능 구현 순서는 #83과 #85의 구조·입력 모델,
#86~#88의 작성 기반, #89~#98의 일반 문서·고급 개체입니다. 각 이슈의 완료
조건은 별도로 유지합니다. 아래 검사 기반을 추가했다고 편집기 전체를 완료하거나
실험 기능을 production으로 승격하지 않습니다.

후보마다 [공통 Office QA 목록](office-qa-checklist.md)을 사용합니다. 실제 앱에서
수행한 편집과 헤드리스 재저장, Chromium의 가상 키보드·터치, 실제 OS 입력기·실기기
검사를 각기 기록합니다. 리뉴얼 이후 [실행 근거](release-evidence/office-workbench-qa-2026-12-02.md)에서
문서 편집 제한, Writer 차트 참조, 행렬·중첩 수식 검증을 확인할 수 있습니다.

## 자동 보존 검사

```sh
make docx-compatibility-test
FOLOOM_TEST_LIBREOFFICE=1 make verify web-test compatibility-test package-test package-smoke
```

첫 명령은 corpus의 출처·권리·생성 앱·기능·native 상태·SHA-256을 검사합니다.
등록되지 않은 DOCX 또는 manifest와 다른 bytes는 실패합니다. 복사본에 실제
본문·표 변경을 저장하고 다시 열어 대상 밖 XML과 다른 package part를 비교합니다.
서로 다른 한글·이모지·공백·XML 특수 문자·조합 문자로 세 번 저장·재열기하여
반복 저장에 따른 변형 누적도 검사합니다. 단순한 no-op 반복은 이 검사를 대신하지
않습니다. 기존 DOCX CI의 adapter 검사에서 같은 테스트를 실행합니다.

native 앱에서 확인할 adapter 저장 결과는 새 절대 경로에 내보낼 수 있습니다.

```sh
DOCX_COMPATIBILITY_OUTPUT=/tmp/docx-candidate-unique make docx-compatibility-test
```

원본 corpus는 직접 열어 수정하지 않습니다. 출력 경로에 같은 이름이 있으면
실패하여 기존 자료를 덮어쓰지 않습니다. 결과 파일은 사용자 문서가 없는 합성
자료이며 생성된 출력과 스크린샷은 커밋하지 않습니다.

사용자 XML이 연결된 평문 컨트롤은 표시값과 XML 텍스트, 기존 ID·잠금·관계,
비대상 ZIP 부분을 대조합니다. 저장 후 두 값이 함께 바뀌는지 확인하고 공유
저장소, 기존 값 불일치, 보호 범위 요청은 파일과 리비전이 유지되는지 확인합니다.
Writer가 별도 사본에 보존한 연결도 Foloom에서 다시 편집합니다.

본문 최상위의 데이터 바인딩 없는 반복 구역은 항목 텍스트, 구조 제한 및
실행 취소를 검사합니다. 복제본에는 고유한 컨트롤·문단 ID가 생기고 기존 항목의
굵게 표시가 유지됩니다. Chrome 1440·390px와 MCP에서 수정·복제·삭제·실행 취소를
검증했습니다. LibreOfficeDev Writer 26.8.0.0.alpha0는 재저장할 때 수정한 값과
복제한 값, 앞뒤 문단을 유지했으나 반복 구역·항목 표식을 제거했습니다. Word의
저장·재열기 및 데이터 바인딩·복합 항목은 [#301](https://github.com/qtaghdi/foloom/issues/301)에 남아 있습니다.

반복 구역을 처음 만드는 흐름은 Chrome 1440px·390px와 MCP에서
검증했습니다. 새 구역과 각 항목의 SDT ID, 문단 ID, Word 호환 모드 15와
문서 관계를 대조했습니다. 기존 호환 설정과 보호 범위에서 쓰기가 거절되는지
확인했고 실행 취소 후 원본 바이트가 복원됐습니다. LibreOfficeDev Writer
26.8.0.0.alpha0는 새 항목과 앞뒤 문단을 PDF와 다시 저장한 DOCX에 남겼지만
반복 표식을 제거했습니다. Foloom에서 재저장본을 다시 열었습니다. 활성화된
Word에서의 직접 편집과 재저장은 [#301](https://github.com/qtaghdi/foloom/issues/301)에 남아 있습니다.

### DOCX 확인란 검증

Chrome 1440px·390px와 MCP에서 기본 Word 확인란을 삽입하거나 상태를 바꾸고,
실행 취소 후 원본 바이트 복원을 확인했습니다. 기존 확인란의 상태 변경은
`word/document.xml`만 바꾸었고 원래 SDT ID를 보존했습니다. 오래된 상태와
내용 잠금, 사용자 지정 기호, 값과 표시가 다른 확인란의 쓰기를 거절했습니다.
LibreOfficeDev Writer 26.8.0.0.alpha0가 PDF에 선택·미선택 기호를 표시하고
DOCX 재저장본에 기호, 선택 상태와 컨트롤 이름·ID를 유지했습니다. 재저장한
확인란도 Foloom에서 다시 편집했습니다. Word 직접 편집 및 재저장은
[#301](https://github.com/qtaghdi/foloom/issues/301)에 남아 있습니다.

### Writer 부동 그림의 세로 위치 검증

Writer가 다시 저장한 위아래 감싸기 그림의 세로 위치를 Chrome 1024px·390px와
MCP에서 바꿨습니다. 25pt를 45pt로 바꾸자 Writer PDF에서 그림과 뒤 문단이
20pt 내려갔고, 가로 위치·그림 크기·앞 문단의 좌표는 같았습니다.
Foloom의 저장 결과에서 문단 기준 좌표와 위 간격 외의 문서 XML과 패키지
내용이 같았고, 실행 취소는 원본 바이트를 복원했습니다. Writer 재저장본의
가로 위치와 감싸기는 유지됐으며 0pt는 1트윕으로 반올림됐습니다. 세 사본을
Foloom에서 다시 열어 편집 가능한 거리와 그림 데이터를 확인했습니다.

### Writer 부동 그림의 인라인 전환

Writer에서 위아래 감싸기와 사각 감싸기로 다시 저장한 합성 PNG를
Chrome과 MCP에서 인라인으로 전환했습니다. 그림의 크기·drawing ID·대체
텍스트·미디어와 주변 문단을 대조했습니다. 번호 캡션이 있는 경우 Writer
재저장과 PDF에서 `그림 1`의 문구가 그림 아래에 남았습니다. 사각 감싸기의
본문은 그림 옆 대신 그림 아래에서 시작했고 앞 문단의 위치와 그림 크기는
같았습니다. 참조 범위가 걸린 그림은 전환이 거절됐으며, 실행 취소는
기존 부동 그림의 저장 바이트를 복원했습니다. Microsoft Word의 직접
편집·저장은 [#92](https://github.com/qtaghdi/foloom/issues/92)에서 추적합니다.

### Writer 번호 캡션과 그림 다시 이동

Writer 26.8.0.0.alpha0에서 다시 저장한 본문·단순 표 셀 DOCX를 열었습니다.
Chrome 1280·1024·390px와 MCP에서 인라인 그림과 분할된 번호 캡션을
같은 구역·같은 셀 안의 앞 문단 위로 옮기고 저장·재열기했습니다. 번호
필드와 북마크, 본문 참조, 다른 셀과 미디어 바이트가 유지됐습니다. 실행
취소가 원본 바이트를 복원했고, 다른 필드와 이동 경계는 거절했습니다.
Writer 재저장과 PDF에서 번호가 1로 남았고 링크의 클릭 위치도 유지됐습니다.
PDF 링크는 13.45pt 위로 옮겨진 캡션을 가리켰습니다.
[보존 검사](../internal/formats/docx/picture_writer_caption_move_test.go)

Writer 26.8.3.1에서 저장한 고정 폭 표에서 사진·번호 캡션을 같은 행의 인접한
빈 셀로 옮겼습니다. Chrome과 MCP에서 저장·실행 취소·다시 실행·재열기를
확인했습니다. Word 본문 part만 바뀌었고 그림과 관계는 원본 바이트를 유지했습니다.
Writer 재저장과 PDF에서 번호는 1을 유지했고 본문의 번호 클릭 위치는 같았으며
대상 북마크는 새 셀로 이동했습니다.
[옆 셀로 이동하는 경우의 보존 검사](../internal/formats/docx/picture_caption_cell_move_test.go)

Chrome과 MCP는 Writer 26.8.3.1 저장본의 본문·표 셀에서 그림 번호와 문구를
표시하고 REF가 캡션을 가리키는지 확인했습니다. 잠긴 번호 필드는 기존 보호
표시를 유지했고 표시 번호에 대한 쓰기는 거절됐습니다. 열기와 링크 이동은
파일 바이트를 바꾸지 않았으며 Writer 재저장에서 번호와 링크 목적지를 다시
확인했습니다.
[그림 필드 표시 검사](../internal/formats/docx/figure_field_preview_test.go)

### Writer REF와 PAGEREF 표시

Writer 26.8.3.1 저장본의 REF 링크와 PAGEREF의 저장된 쪽 번호를 Chrome과
MCP에서 확인했습니다. 미계산 쪽 번호와 끊긴 북마크의 안내가 유지됐습니다.
잠겼거나 명령을 검증할 수 없는 필드는 보호됐습니다. 필드 주변 본문을 편집하면
해당 run만 바뀌었고, Writer 재저장과 PDF에서도 번호와 링크 대상이 유지됐습니다.
[참조 필드 표시 검사](../internal/formats/docx/bookmark_field_projection_test.go)

### Writer 표 셀 차트 편집

Writer 26.8.3.1 저장본에서 고정 폭 셀의 막대 차트를 Chrome과 MCP로
편집했습니다. 제목·비율 유지 크기·배치 제거를 따로 저장하고 재열기와
실행 취소를 확인했습니다. 셀의 최대 너비를 넘는 요청은 거절했고, 차트를
제거할 때 오른쪽 셀과 원본 차트 part를 유지했습니다. Writer가 다시 저장한
차트는 같은 셀에 남았고 격자·drawing ID·계열 값과 새 제목이 유지됐습니다.
[표 셀 차트 보존 검사](../internal/formats/docx/chart_cell_test.go)

### Writer의 여러 구역에서 각주와 미주 번호

Writer 26.8.3.1이 다시 저장한 두 구역의 연속 로마 숫자에서 Chrome
1440px·390px, MCP와 Writer PDF가 `iv, v, vi, vii`로 일치했습니다.
구역별 재시작을 지정한 합성 각주·미주는 Chrome과 MCP에서 `iv, v, iv, v`를
표시했습니다. Writer는 각주 재시작 속성을 저장하지만 PDF에서 번호를 이어 갔고,
미주의 재시작 속성은 다시 저장할 때 제거했습니다. 두 결과는 별도로 기록합니다.
MCP에서 한 각주의 내용을 수정했을 때 `word/footnotes.xml`만 변경됐고, 오래된
리비전 거절과 실행 취소는 각각 확정본과 원본 바이트를 유지했습니다.
[구역 번호 회귀 검사](../internal/formats/docx/note_numbering_test.go)

### Writer의 문단 스타일 들여쓰기와 간격

Writer 26.8.3.1이 내보낸 문서에서 기준 스타일 연결을 복구하고 본문 중복
설정을 제거해 스타일 상속 사례를 만들었습니다. Chrome 1440px·390px와
MCP에서 자식 스타일의 시작 들여쓰기, 첫 줄, 앞 간격과 줄 간격을 해제했습니다.
자식의 끝 들여쓰기·뒤 간격과 직접 본문 들여쓰기는 유지됐습니다. Foloom은
스타일 part만 변경했고, 오래된 리비전과 같은 속성의 동시 지정 요청은 거절했습니다.
Writer PDF에서 자식 문단의 시작 위치가 기준 문단과 같아졌으며, Writer가 다시
저장한 뒤에도 PDF의 네 기준 문구 위치가 일치했습니다.
[스타일 상속 검사](../internal/formats/docx/style_definitions_test.go)

### DOCX SmartArt 구조 검증

Basic Process와 Hierarchy의 Word 생성 템플릿에서 논리 노드와 연결,
레이아웃, 색, 스타일 및 그리기 part를 확인합니다. Basic Process 형제 8개는
파일의 포인트·연결 레코드 순서가 뒤섞였으며 화면은 `srcOrd` 0~7을 따릅니다.
Hierarchy는 부모·자식 관계를 확인하고 빈 말단 항목은 생략합니다.
중복·누락·순환 연결을 만난 경우 기존 도형 문구 목록을 표시합니다.
Chrome 1440px·390px와 MCP에서 원본과 LibreOfficeDev Writer 26.8.0.0.alpha0
재저장본의 관계·순서가 일치했습니다. Writer가 만든 두 PDF에도 도형 문구가
표시됐습니다. MCP에서 인접 문단을 저장했을 때 `word/document.xml`만
바뀌었고 실행 취소는 원본 바이트까지 복원했습니다.
기존 Basic Process 문구의 변경은 논리 데이터와 표시용 drawing part만
바꿨습니다. Word 생성 원본과 Writer 재저장본을 Chrome 1440px·390px와
MCP에서 편집하고, Writer PDF와 DOCX 재저장본에서 새 문구를 확인했습니다.
Writer PDF는 기존 도형 너비에 맞춰 긴 문구를 여러 줄로 배치했습니다.
오래된 값이나 두 part의 기존 문구가 다를 때 요청을 거절했고 실행 취소하면
원본 바이트가 복원됐습니다.
같은 Basic Process의 마지막 단계를 추가하거나 삭제한 결과도
Chrome 1440px·390px와 MCP에서 검증했습니다. 논리·표시 노드와 화살표 수,
고유 ID와 연결, 배치 폭, 원본 복구를 비교했습니다. 두 SmartArt part만 바뀌었고,
Writer 26.8 PDF는 변경된 단계와 화살표를 표시했습니다. Writer가 재저장한 네
사본에서 다음 구조 편집도 허용됐습니다. Word에서 하는
직접 편집·저장은 [#299](https://github.com/qtaghdi/foloom/issues/299)에 남아 있습니다.
빈 DOCX에서 만든 기본 프로세스는 Chrome 1440px·390px와 MCP에서
저장·재열기·실행 취소를 확인했습니다. Writer는 2·3·12단계의 데이터,
레이아웃, 색, 스타일, 그리기 part를 다시 저장했습니다. 12단계 PDF에는
UTF-8 48바이트 문구가 대비가 충분한 상자 안에서 여러 줄로 표시됐습니다. 캐시를 제거한 시험
사본에서 Writer가 레이아웃과 원본 데이터로 단계를 다시 그렸습니다.
Mac용 Word 16.115.2는 2·3·12단계 파일을 열어 전체 문구와 기본 프로세스의
SmartArt 접근성 역할을 표시했습니다. Writer의 두 단계 PDF에서 한글을
시각적으로 확인할 때는 번들의 Fontconfig 설정 파일과 경로를
`FONTCONFIG_FILE`과 `FONTCONFIG_PATH`로 지정해 호스트 글꼴을 사용했습니다.
Word에서 편집하고 재저장하는
검증에는 활성화된 Word가 필요합니다.
Word 원본과 Writer 재저장본의 인라인 Basic Process 개체 삭제를 Chrome과
MCP에서 확인했습니다. 폴룸은 선택한 run만 제거하고 다섯 다이어그램 part와
관계를 보존했습니다. 다시 연 폴룸과 Writer PDF에서 개체가 사라지고 앞뒤
기울임·굵은 텍스트가 유지됐습니다. Writer 재저장 단계에서는 사용하지 않는
다이어그램 part를 제거했습니다. 숨은 공유 배치는 삭제를 거절했고 실행 취소는
폴룸의 변경 전 파일 바이트를 복원했습니다.
실제 Word 문서와 Writer 재저장 문서에서 공통 인라인 Basic Process
문단을 인접 일반 문단의 위·아래로 옮겼습니다. 두 문단의 XML 바이트를
그대로 바꿨고 그림 캐시·배치 식별자·문단 서식·다른 part를 비교했습니다.
Writer PDF에서 8개 단계가 의도한 위치에 렌더링됐고 재저장 사본에서
같은 순서와 Foloom 이동 가능 여부를 확인했습니다. [이동 검사](../internal/formats/docx/smartart_move_test.go)
Word 원본과 Writer 재저장본의 인라인 프레임 너비를 432pt에서 324pt로
줄였습니다. 양쪽 Writer PDF의 144 DPI 이미지에서 도형 범위가
857 × 80px에서 642 × 60px로 줄고 여덟 문구가 모두 표시됐습니다.
Writer 재저장과 Foloom 재열기에서 크기·문구와 편집 가능 여부를 확인했습니다.
Mac용 Word도 결과 파일을 네이티브 SmartArt로 열고 여덟 문구를 표시했습니다.
프레임과 캐시만 변경한 것과 정확한 실행 취소를 확인했습니다.
[크기 검사](../internal/formats/docx/smartart_resize_test.go)
[Basic Process 시험 파일](https://github.com/tonybaloney/word-smartart-skill/blob/b867e4b65d1f55961a69aa0955072fbaa8edc22c/templates/basic_process.docx), [Hierarchy 시험 파일](https://github.com/tonybaloney/word-smartart-skill/blob/b867e4b65d1f55961a69aa0955072fbaa8edc22c/templates/hierarchy.docx).

## 기능별 지원표

`보존`은 현재 합성 fixture 또는 adapter 검사가 다룬 범위이며 모든 외부 문서에
대한 보장이 아닙니다. 표시와 편집은 서로 다른 기준으로 판단합니다.

| 기능 | 표시·편집 | 보존·재열기 증거와 남은 범위 |
| --- | --- | --- |
| 본문·혼합 run·입력 | 고른 문단의 추가·분리·병합·이동, 혼합 run 선택과 서식 붙여넣기를 지원합니다. Foloom에서 복사한 탭·연속 공백·줄바꿈이 유지됩니다. 새 문단에 Word ID를 저장합니다. | 합성 corpus의 대상 밖 XML과 반복 저장, Chrome의 범위 선택과 macOS 한글 입력을 확인했습니다. 앞 쪽 나눔이 있는 문단은 Chrome·MCP에서 분리했고 Writer PDF에서 둘째 쪽의 두 문단과 기울임·가운데 정렬을 확인했습니다. 혼합 서식으로 끝나는 구역은 굵게·기울임·밑줄과 세로/가로 두 쪽, 공유 머리글·쪽 번호를 유지했습니다. 복합 보호 경계, 일본어·중국어 실제 입력기와 모바일 키보드는 추적 중입니다. [#83](https://github.com/qtaghdi/foloom/issues/83), [#85](https://github.com/qtaghdi/foloom/issues/85), [#234](https://github.com/qtaghdi/foloom/pull/234), [#246](https://github.com/qtaghdi/foloom/pull/246) |
| 글자·문단 서식·스타일 | 지원 글자 서식, 문단 정렬·간격·방향, 문단·글자 스타일과 언어를 지정합니다. 편집 run과 가져온 문단·글자 스타일의 라틴·동아시아 글꼴을 따로 지정합니다. | 부분 run 및 스타일을 변경한 뒤 주변 속성과 테마 글꼴, 직접 서식 보존을 비교했습니다. Chrome에서 문단 가운데의 서식 커서로 라틴 문자와 한글을 차례로 입력해 선택한 서식과 인접 run 보존을 확인했습니다. 테마 조판과 Word에서의 고급 혼합 서식은 추적 중입니다. [#87](https://github.com/qtaghdi/foloom/issues/87), [#184](https://github.com/qtaghdi/foloom/pull/184), [#198](https://github.com/qtaghdi/foloom/pull/198), [#238](https://github.com/qtaghdi/foloom/pull/238) |
| 목록·탭 | 글머리·번호·상위 번호를 포함한 다단계 목록과 지원하는 탭 정지점·리더를 편집합니다. 소수점 탭은 브라우저 언어에 맞춰 표시합니다. | LibreOffice의 복합 목록 재저장과 영문 소수점 탭 위치를 확인했습니다. Chrome 영문·독문 및 390px 화면에서 소수점 위치를 비교했고 미리보기 다운로드는 원본과 바이트 단위로 일치했습니다. 번호 ID와 수준을 따로 상속하는 목록은 Writer의 번호 순서와 비교했습니다. 문단 스타일로 번호를 상속한 복합 목록의 하위 항목을 새 번호로 시작하고 Writer에서 순서를 확인했습니다. 간접 번호 스타일 연결과 복합 탭 조판은 계속 추적합니다. [#89](https://github.com/qtaghdi/foloom/issues/89), [#224](https://github.com/qtaghdi/foloom/pull/224), [#226](https://github.com/qtaghdi/foloom/pull/226) |
| 표 | 단순 표의 삽입·삭제, 행·열과 높이 등을 변경합니다. 병합·중첩 및 복합 범위가 있는 표의 구조를 보호합니다. | 사각 표의 바뀌지 않은 셀을 비교했고 표로 시작하는 문서의 원본 표를 유지했습니다. [#91](https://github.com/qtaghdi/foloom/issues/91), [#206](https://github.com/qtaghdi/foloom/pull/206) |
| 그림 | 지원 인라인 그림을 삽입·교체·삭제하고 크기·회전·자르기·대체 텍스트·캡션을 편집합니다. 그림과 번호 캡션을 본문과 단순 표의 같은 셀 안이나 같은 행의 지원 빈 셀로 함께 옮기고 전용 인라인 그림 문단을 정렬하거나 위아래 감싸기로 전환합니다. Writer에서 가져온 지원 부동 그림의 가로·세로 위치를 바꿉니다. | media 및 관계 파일과 저장·실행 취소 바이트를 비교했고 LibreOffice에서 캡션 순서, 위아래 감싸기 위치와 인라인 복원을 확인했습니다. 셀 안 이동은 번호·그림·인접 셀 보존과 실행 취소도 검사합니다. Chrome과 MCP로 옮긴 Writer 부동 그림은 PDF에서 바꾼 축만 이동했습니다. 세로 편집은 뒤쪽 문단의 공간을 함께 조절했고 앞쪽 문단과 그림 크기는 유지됐습니다. 임의 좌표·다른 감싸기·복합 구조와 Word 직접 확인은 추적 중입니다. [#92](https://github.com/qtaghdi/foloom/issues/92), [#222](https://github.com/qtaghdi/foloom/pull/222), [#241](https://github.com/qtaghdi/foloom/pull/241), [#251](https://github.com/qtaghdi/foloom/pull/251) |
| 용지·구역·머리글·인쇄 | 용지·여백·구역 경계, 지원 머리글·바닥글, 홀짝·첫 페이지, 일부 쪽 번호 설정과 인쇄를 제공합니다. | Chrome과 LibreOffice PDF에서 단일 단 연속 구역의 같은 쪽 이어쓰기, 다음 단의 쪽 넘김과 뒤따르는 홀짝 빈 쪽을 비교했습니다. 여러 단·복합 설정과 Word 자동 조판은 계속 추적합니다. [#90](https://github.com/qtaghdi/foloom/issues/90), [#93](https://github.com/qtaghdi/foloom/issues/93), [#233](https://github.com/qtaghdi/foloom/pull/233) |
| 링크·북마크·각주·필드 | 지원 링크·북마크·각주·미주, 일부 상호 참조, 날짜, 제목 목차와 그림·표 목록을 작성하거나 갱신합니다. 기존 내부 링크의 대상을 바꾸고, 번호가 붙은 표 캡션을 작성하거나 지원하는 텍스트 상호 참조의 저장값을 갱신할 수 있습니다. | LibreOffice에서 날짜·목차·번호 목록 및 각주·미주를 재저장했습니다. Writer 목차의 평문 또는 북마크 링크가 있는 항목 제목을 갱신했고, 기존 필드 명령, 쪽 번호 캐시와 목차 컨트롤 보존을 비교했습니다. 복합 참조의 구조 편집과 Word 페이지 번호 재계산은 추적 중입니다. [#95](https://github.com/qtaghdi/foloom/issues/95), [#217](https://github.com/qtaghdi/foloom/pull/217), [#228](https://github.com/qtaghdi/foloom/pull/228), [#236](https://github.com/qtaghdi/foloom/pull/236), [#244](https://github.com/qtaghdi/foloom/pull/244), [#250](https://github.com/qtaghdi/foloom/pull/250), [#253](https://github.com/qtaghdi/foloom/pull/253) |
| 주석·변경 추적 | 지원 주석과 답글·해결, 텍스트·굵게·기울임·밑줄·취소선·문단 정렬의 변경 기록과 수락·거절을 제공합니다. | 지원하는 Word 변경 기록의 마크업과 원래 서식 복원을 비교했습니다. 복합 변경과 외부 편집기 간 위치 보존은 추적 중입니다. [#96](https://github.com/qtaghdi/foloom/issues/96), [#197](https://github.com/qtaghdi/foloom/pull/197), [#202](https://github.com/qtaghdi/foloom/pull/202), [#231](https://github.com/qtaghdi/foloom/pull/231) |
| 고급 개체 | [유형별 작성·표시·편집 지원표](docx-editing.md#고급-개체) | [고급 개체 QA](#고급-개체-qa)에서 브라우저, 패키지, Writer, Word 증거와 남은 동작을 확인합니다. [#97](https://github.com/qtaghdi/foloom/issues/97) |
| 이력·복구·탐색 | 확정 이력과 초안 이력, 내보내기, 복구와 검색·개요를 제공합니다. 원격 복원 작업을 활동에서 확인할 수 있습니다. | Chrome에서 서버 재시작, 확정 복구, 선택과 원격 화면 및 검색 위치를 확인했습니다. 실제 Word 및 보조 입력 검증은 개별 이슈에서 추적합니다. [#86](https://github.com/qtaghdi/foloom/issues/86), [#88](https://github.com/qtaghdi/foloom/issues/88), [#94](https://github.com/qtaghdi/foloom/issues/94), [#98](https://github.com/qtaghdi/foloom/issues/98), [#223](https://github.com/qtaghdi/foloom/pull/223) |

일반 인라인 텍스트 상자는 크기, 이동·삭제, 원본과 이력을 각각 검사합니다.
250 × 60pt로 저장한 상자의 외곽 크기를 Writer 재저장 뒤 확인하고, 대체
DrawingML/VML의 텍스트와 앞뒤 일반 문단을 비교합니다. 그룹과 부동 상자는
쓰기 거절 시 리비전과 바이트가 유지되는지 확인합니다. [#298](https://github.com/qtaghdi/foloom/issues/298)

날짜·드롭다운에서는 삭제 잠금과 값 잠금을 각각 재현합니다. 날짜 표시 형식마다
윤일, ISO 리비전 확인, Writer 재저장 뒤 기존 형식으로 다시 편집하는 동작을 검사합니다. Writer에서
저장한 사본에서 잠금, ID와 값을 비교하고, Writer가 같은 서식의 여러 텍스트
구간으로 나눈 드롭다운을 Foloom에서 다시 편집합니다. [#301](https://github.com/qtaghdi/foloom/issues/301)

내장 개체는 저장된 PNG·JPEG, 원래 유형과 내장 Office 사본을 각각 검사합니다.
브라우저와 MCP에서 명시적인 다운로드 전에는 별도 파일을 만들지 않고,
인접 본문을 저장해도 개체·관계·그림 부분을 비교합니다. Writer가 EMF 미리보기를
만든 파일에서 Foloom이 지원 패키지 사본을 계속 제공하는지 확인합니다. 아이콘형
개체에 다른 형식이나 공유 관계를 거부하고, 허용된 교체에서 대상 부분만 바뀌며
저장·재열기·실행 취소에 원본과 리비전이 반영되는지 확인합니다.
[#300](https://github.com/qtaghdi/foloom/issues/300)

Writer 26.8.3.1에서 저장한 네 단계 기본 프로세스에서 Chrome과 MCP로
인접 단계 순서를 바꿨습니다. 연결 화살표와 단계의 논리·표시 ID, 레이아웃,
색, 테마, 관계를 유지한 채 데이터와 표시 part를 갱신했습니다. 실행 취소는
원본 파일을 바이트 단위로 복원했습니다. Writer 재저장과 PDF에서 바뀐 순서를
확인했습니다.
[단계 순서 보존 검사](../internal/formats/docx/smartart_process_reorder_test.go)

### 다음 단 구역 나눔

Writer 26.8.3.1로 만든 1단·2단 합성 문서의 첫 문단 뒤에 Chrome
1440px·390px와 MCP에서 새 구역을 삽입했습니다. OOXML에는 문단 끝
단 나눔 대신 다음 구역의 `w:type="nextColumn"`이 저장됐습니다.
용지, 단 수와 간격, Writer가 쓰는 꺼진 양식 보호·가로쓰기 기본값이
그대로 남았고 `word/document.xml` 밖의 part는 동일했습니다. 마지막
본문이나 오래된 리비전은 거절하며 실행 취소·다시 실행은 파일 바이트를
복원합니다.

1단 문서는 Chrome과 Writer PDF 모두 두 번째 문단을 다음 쪽에 놓았습니다.
두 시험 문서에서 Writer가 저장본을 다시 내보낼 때 원래 `nextColumn`을
다른 구역 유형으로 변환했습니다. 2단 문서에서는 `continuous`와
`nextPage`를 사용했고 본문 세 문단을 유지했습니다. 그 문서의 정확한
다음 단 조판과 Word 재저장은 [#90](https://github.com/qtaghdi/foloom/issues/90)에서 추적합니다.

## 고급 개체 QA

| 유형 | 실제 진입점과 회귀 근거 | Word 직접 확인 |
| --- | --- | --- |
| 인라인·구조 수식 | 삽입의 수식과 MCP `update_math`. OMML, 위치, 주변 XML, 지원 분수·제곱근·행렬·중첩 말단을 비교합니다. 지원 표시 수식 문단 이동과 구조 수식 전체 삭제는 Chrome·MCP와 Writer의 PDF·재저장으로 확인합니다. [표시 수식 이동 검사](../internal/formats/docx/display_math_move_test.go) [삭제 검사](../internal/formats/docx/math_delete_test.go) [일반 수식](../internal/formats/docx/objects_test.go), [행렬](../internal/formats/docx/matrix_test.go), [중첩 수식](../internal/formats/docx/nested_math_test.go) | 유형별 편집·재저장 검증 남음 |
| 선·사각형·텍스트 상자·그룹 | 삽입의 도형과 텍스트 상자 도구, 해당 MCP 동작. 단독 문단 이동, 인라인 크기·삭제, 지원 부동 앵커와 보호된 그룹의 원본을 확인합니다. [앵커](../internal/formats/docx/imported_shape_test.go), [고정 상자](../internal/formats/docx/textbox_size_test.go), [Writer 근거](release-evidence/office-formats-roadmap-2026-12-02.md) | 배치·대체 표현을 포함한 유형별 편집·재저장 검증 남음 |
| 차트·연결 데이터 | 삽입의 차트 편집과 MCP. 고유 drawing ID, 관계, 단일 직접 값, 명시적 내장 XLSX 셀과 캐시, 이동·삭제·실행 취소를 비교합니다. [작성](../internal/formats/docx/chart_insert_test.go), [내장 데이터](../internal/formats/docx/chart_workbook_test.go), [모호한 참조](https://github.com/qtaghdi/foloom/issues/381) | 합성 원형 열기 확인. 타 유형과 직접 편집·재저장 남음. [#97](https://github.com/qtaghdi/foloom/issues/97) |
| SmartArt | 삽입의 새 프로세스와 문구·단계 도구, MCP. 내부 관계, 논리·표시 동기화, 개체 삭제 뒤 관계·사용하지 않는 part의 유지, 실행 취소와 Writer 재저장 확인. [배치 삭제 검사](../internal/formats/docx/smartart_delete_test.go) [구조 검사](../internal/formats/docx/smartart_process_test.go), [작성 검사](../internal/formats/docx/smartart_insert_test.go), [SmartArt 표본](#docx-smartart-구조-검증) | Mac Word 16.115.2에서 열기와 네이티브 개체 인식 확인. 직접 편집·재저장 남음 |
| 콘텐츠 컨트롤 | 삽입의 컨트롤·반복 구역 도구와 MCP. ID·형식·값·잠금, 저장·거절·실행 취소 확인. [평문](../internal/formats/docx/content_control_test.go), [날짜](../internal/formats/docx/control_date_test.go), [확인란](../internal/formats/docx/control_checkbox_test.go), [#301](https://github.com/qtaghdi/foloom/issues/301) | 유형별 직접 편집·재저장과 반복 구역 구조 비교 남음 |
| 내장 Office 개체·OLE | 브라우저의 저장된 대체 그림과 사본 다운로드, MCP의 명시적 다운로드·동일 형식 교체. 개체 관계와 외부·공유 쓰기 거절 확인. [내장 개체 검사](../internal/formats/docx/embedded_test.go), [#300](https://github.com/qtaghdi/foloom/issues/300) | 별도 사본은 해당 앱에서 로컬 편집. Word 호스트에서의 OLE 열기·교체 재저장 검증 남음 |

1. 지원하는 각 원본 개체를 먼저 다운로드하고 주변 본문 저장 뒤 대상 part, 관계,
   공유 데이터와 drawing ID를 비교합니다. 그룹의 계층·테마·감싸기·대체
   표현과 외부·모호한 차트 참조는 보존 및 쓰기 거절에서 시작합니다.
2. 작성·수정·이동·크기·삭제는 [개체별 지원표](docx-editing.md#고급-개체)에
   있는 각각의 경로에서 저장, 재열기, 실행 취소를 확인합니다. 복합 수식의
   이동·크기, SmartArt의 복합 배치와 그룹 조작은 열린
   [#97](https://github.com/qtaghdi/foloom/issues/97)에서 다룹니다.
3. Writer가 만든 PDF와 DOCX를 비교하고 Foloom에서 재열기합니다. 지원 범위를
   벗어난 원본도 별도 사본으로 검증합니다. 활성화된 Word로 문구·값·위치·구조를
   수정하고 저장·재열기한 뒤 복합 개체가 섞인 파일에서도 part를 대조합니다.
   [Word 검증 #304](https://github.com/qtaghdi/foloom/issues/304),
   [SmartArt #299](https://github.com/qtaghdi/foloom/issues/299),
   [콘텐츠 컨트롤 #301](https://github.com/qtaghdi/foloom/issues/301).

### Writer 고정 인라인 텍스트 상자 다시 편집

LibreOfficeDev Writer 26.8.0.0.alpha0에서 재저장한 250×60pt 텍스트
상자를 Chrome 1280·1024·390px와 MCP에서 280×84pt로 바꿨습니다.
Foloom이 저장한 사본에서는 DrawingML의 두 크기와 VML의 크기만
달라졌습니다. 원문, 서식, 고유 ID와 나머지 DOCX 부분을 비교했고
실행 취소가 원본 바이트를 복원했습니다. Writer PDF에서 앞 문단 및
상자의 한글·영문 위치가 유지됐고 뒤 문단은 24pt 아래로 이동했습니다.
Writer를 한 번 더 거친 280×84pt 파일을 Foloom에서 열어 270×72pt로
재편집했습니다. 크기가 다른 호환 표현이나 VML 자동 크기 조절은
거절했습니다. [보존 검사](../internal/formats/docx/textbox_writer_size_test.go)

### Writer 표시 수식 이동

LibreOfficeDev Writer 26.8.0.0.alpha0로 재저장한 합성 DOCX에 제곱근
129와 분수 29/11을 넣었습니다. Chrome 1280·1024·390px와 MCP에서
제곱근 문단을 위아래로 옮기고 저장·재열기했습니다. Foloom 출력에서
`word/document.xml`의 인접한 두 문단만 자리를 바꿨고, 표시 수식의
왼쪽 정렬과 다른 분수의 XML은 유지됐습니다. 실행 취소는 이전 저장본의
바이트를 복원했습니다. Writer 재저장 뒤 Foloom에서 사본을 다시 열었고,
Writer PDF에서 제곱근이 원래 가로 좌표를 유지한 채 앞 문단 위로
이동하며 분수 좌표는 유지되는 것을 확인했습니다.


## native 검증 절차

1. 공개 또는 저장소 소유 자료만 사용하고 생성 앱·버전·날짜·사용 권한·기능·
   SHA-256을 manifest에 기록합니다. 개인 문서와 계정 metadata는 포함하지 않습니다.
2. 원본을 복사하고 adapter로 편집·저장한 파일을 별도 native 검증 폴더로 내보냅니다.
3. Word와 LibreOffice에서 복구 모드를 사용하지 않고 엽니다. 복구·손상 경고,
   페이지·본문·표·개체 누락, 글꼴 대체와 배치 차이를 기록합니다.
4. native 앱에서 텍스트와 해당 기능을 수정하고 다른 파일로 저장한 뒤 다시 엽니다.
   adapter에서도 재열기하여 텍스트·관계·스타일·번호·고유 ID·참조를 대조합니다.
   native 앱의 재직렬화에는 byte 동일성을 요구하지 않으며 의미와 시각을 비교합니다.
5. OS·앱 버전·글꼴·화면 크기·fixture와 candidate commit·해시·실행 단계·
   관찰 결과·미검증 항목을 PR에 기록합니다. 성공한 단계를 다른 단계로 확대하지 않습니다.

## 승격 gate

- 모든 필수 기능에 보존·표시·편집·native 재편집 증거를 연결합니다.
- 데이터 손실·기본 작성 차단·거짓 저장 성공과 남은 보안 결함이 없어야 합니다.
- 실패·취소·stale revision·외부 writer·원자 저장 실패에서 파일과 초안을 보존합니다.
- 새 기능에도 ZIP/XML·크기 제한, 인증·Origin, 외부 연결·필드·코드 비실행을 유지합니다.
- UI의 입력·저장·다운로드·재열기, 세 viewport·IME·키보드·접근성·성능을 검증합니다.
- DOCX 전체 검사와 XLSX 회귀를 통과하고 알려진 차이와 남은 native 수동 검사를 공개합니다.
- 최종 후보의 Word·LibreOffice 검증이 없으면 실험 상태를 유지합니다.
  공개 배포와 PR 병합은 소유자의 별도 요청을 따릅니다.

## 2026-11-05 실행 범위

macOS의 Microsoft Word 16.114.4에서 `generated-basic.docx` 복사본을 읽기
전용으로 열었습니다. 복구 대화상자 없이 한글·반복 텍스트·굵게·기울임과 1행
2열 표의 A/B를 확인했습니다. 이어 실제 adapter가 저장·내보낸
`generated-basic.docx`도 복구 대화상자 없이 열어 `changed longer 한글`과
`표 변경`, 수정하지 않은 굵게·기울임·반복 text를 확인했습니다. 이는 adapter
저장 결과의 native 읽기 증거이며 Word에서 다시 수정·저장한 증거는 아닙니다.

Word가 활성화되지 않아 작성·편집·저장이 비활성 상태였습니다. Word 생산 fixture
확보, native 수정·저장·재열기, 정량 시각 비교와 LibreOffice 검증은 남아 있습니다.
구독이나 계정 설정은 변경하지 않았습니다. 따라서 #84 전체 완료와 native 편집
호환성을 주장하지 않습니다.

## 2026-11-08 LibreOffice 자동 재저장

macOS 26.7.2에서 번들 LibreOfficeDev 26.8.0.0.alpha0
(`2c87e51eeaa2b413ff4ae097b2705eea1995d8e5`)의 Writer로 Foloom이 편집한
합성 corpus 두 파일을 열고 DOCX로 재저장했습니다. 입력과 출력에서 각각
PDF를 생성해 재저장 결과를 Writer가 다시 열 수 있는지도 확인했습니다.

```sh
qa_dir="$(mktemp -d /tmp/foloom-lo-qa.XXXXXX)"
DOCX_COMPATIBILITY_OUTPUT="$qa_dir/foloom" make docx-compatibility-test
mkdir "$qa_dir/libreoffice" "$qa_dir/pdf-before" "$qa_dir/pdf-after"
soffice --headless --convert-to 'docx:Office Open XML Text' \
  --outdir "$qa_dir/libreoffice" "$qa_dir"/foloom/*.docx
soffice --headless --convert-to pdf --outdir "$qa_dir/pdf-before" "$qa_dir"/foloom/*.docx
soffice --headless --convert-to pdf --outdir "$qa_dir/pdf-after" "$qa_dir"/libreoffice/*.docx
```

- 두 파일의 문단 텍스트와 표 셀 `A`, `표 변경`이 같았습니다.
- `generated-preservation.docx`의 머리글 텍스트, 외부 링크 대상, `PAGE` 명령,
  삽입 변경 기록은 유지됐습니다. Writer가 머리글을 여러 part로 나누고
  단순 필드를 시작·구분·종료 요소가 있는 필드로 바꿨습니다.
- Writer가 합성 파일에 있던 custom XML과 그림 배치에 사용되지 않는
  `word/media/image1.png`를 재저장 중 제거했습니다. Foloom의 저장 결과에는
  두 part가 모두 남아 있었습니다. 배치된 그림의 재저장 검증은 별도로 필요합니다.
- 재저장 전후의 PDF는 모두 Letter 한 쪽이었습니다. 96 DPI RGB 비교에서
  기본 파일은 1,281픽셀, 보존 파일은 1,383픽셀이 달랐습니다.
  이 수치는 동일한 번들 환경의 결과이며 글꼴별 시각 일치를 증명하지 않습니다.

이 실행은 합성 파일의 headless 재저장과 재열기까지 검증했습니다. 실제 입력을
포함한 LibreOffice 검증, 생산 앱에서 만든 대표 fixture, Word의 수정·저장·재열기는
#84에 남아 있습니다.
