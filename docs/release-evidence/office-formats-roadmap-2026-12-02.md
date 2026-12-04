# Office 작성과 출력 QA · 2026-12-02

[이전 작업 공간 증거](office-workbench-qa-2026-12-02.md)에 이어 합성 Office
파일로 작성, 출력 및 재열기를 확인했습니다. 브라우저는 macOS의 Chrome,
로컬 앱은 LibreOfficeDev 26.8 alpha의 Writer·Calc·Impress를 사용했습니다.
Microsoft Office와 모바일 실기기는 별도 상태로 남깁니다.

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX 판본 비교 #370](https://github.com/qtaghdi/foloom/issues/370) | Chrome의 390px 화면과 stdio MCP에서 저장된 판본을 비교했습니다. 별도 검토 사본에 OOXML 삽입·삭제 표기가 들어갔고, Writer 재저장 뒤에도 유지됐습니다. 원본 두 파일은 그대로였고 자동 대응이 모호한 본문은 화면에 표시했습니다. |
| [DOCX 메일 머지 #369](https://github.com/qtaghdi/foloom/issues/369) | CLI의 CSV·XLSX 미리보기에서 매핑 오류를 확인했습니다. 합성 수신자 두 사람의 DOCX를 생성했고, Writer 재저장 뒤 Foloom에서 이름과 본문을 확인했습니다. 원본과 기존 출력의 해시는 유지됐습니다. |
| [XLSX 규칙 #361](https://github.com/qtaghdi/foloom/issues/361) | 브라우저에서 목록·정수 유효성과 숫자 비교·RGB 채우기 규칙을 만들고, 중복 순위 거절, 수정·삭제 및 실행 취소를 확인했습니다. Calc 재저장은 규칙의 범위·연산·색을 유지했습니다. Calc는 서로 다른 범위를 묶으면서 순위를 다시 매겼으므로 Excel 직접 확인이 남습니다. |
| [XLSX 인쇄 #368](https://github.com/qtaghdi/foloom/issues/368) | Chrome의 390px 화면에서 인쇄 영역·배율·반복 제목을 확인하고 PDF를 받았습니다. Calc 출력의 첫 두 장은 A4 가로이며 반복 제목과 수동 페이지 나눔이 유지됐습니다. 11이던 옛 캐시는 42로 재계산됐고, 영역 밖의 셀은 출력에서 제외됐습니다. 별도 인쇄 영역이 없는 시트는 사용 영역을 출력했고 원본 XLSX는 그대로였습니다. |
| [PPTX 기본 개체 #371](https://github.com/qtaghdi/foloom/issues/371) | Chrome 데스크톱과 390px 화면에서 텍스트 상자·도형·PNG를 저장하고 다운로드한 파일을 다시 열었습니다. Impress 재저장 파일의 글자 크기·굵게·기울임, 개체 순서와 이미지 및 Foloom 재열기를 확인했습니다. JPEG와 공유 관계 정리는 Go 테스트로 검사합니다. |
| [PPTX 배치 미리보기 #372](https://github.com/qtaghdi/foloom/issues/372) | Chrome 편집 화면과 썸네일에서 기본 텍스트·도형·이미지를 확인했습니다. 끈 위치가 화면과 저장 좌표에 반영됐으며 같은 파일을 Impress로 열어 실행 결과를 비교했습니다. 테마 상속, 그룹, 잘린 이미지, 효과는 별도입니다. |
| [PPTX 슬라이드 PDF #374](https://github.com/qtaghdi/foloom/issues/374) | Chrome 390px에서 저장본을 미리보고 내려받았습니다. Impress 출력의 12 × 6인치 2페이지에서 배경과 텍스트 순서가 유지됐고 발표자 노트는 제외됐습니다. Escape 포커스 복귀와 원본 바이트 보존을 확인했습니다. |

## 발표, 레이아웃과 확정 편집 추가 확인

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX 일반 텍스트 상자 #298](https://github.com/qtaghdi/foloom/issues/298) | Chrome 390px과 MCP에서 250 × 60pt 고정 크기, 전용 문단 앞뒤 이동, 혼합 문단에서 상자만 삭제, 저장·재열기·실행 취소를 확인했습니다. Writer 재저장 뒤 고정 프레임, 대체 개체와 인접 본문을 확인했습니다. 그룹과 부동 상자 편집은 계속 추적합니다. |
| [XLSX 규칙 표시 #361](https://github.com/qtaghdi/foloom/issues/361) | 겹치는 녹색·호박색 조건 규칙의 우선순위를 바꾸고 Chrome에서 같은 두 셀의 표시색이 바뀌는 것을 확인했습니다. 이 동작은 남아 있는 Excel 재저장 항목과 구분합니다. |
| [XLSX 구조화 표 #364](https://github.com/qtaghdi/foloom/issues/364) | Chrome에서 저장한 헤더로 표를 만들고 겹치는 표를 거절했으며 실행 취소·다시 실행과 390px 대화상자를 확인했습니다. MCP에서 필터 없는 표도 만들었습니다. Calc 재저장 뒤 표의 범위·이름·열 머리글·자동 필터 part가 유지됐습니다. |
| [PPTX 레이아웃 #373](https://github.com/qtaghdi/foloom/issues/373) | 등록된 레이아웃으로 장을 추가하고 같은 마스터 안에서 지원 기존 장의 레이아웃을 바꿨습니다. Impress에서 흰색·보라색 배경을 비교했습니다. 기존 장을 바꿀 때 관계의 대상 외 다른 패키지 부분은 유지됩니다. 마스터·테마 직접 편집은 계속 추적합니다. |
| [PPTX 발표자 노트와 슬라이드 쇼 #374](https://github.com/qtaghdi/foloom/issues/374) | Chrome에서 노트를 수정한 뒤 발표자와 관객 창을 열고 양쪽에서 키보드로 진행했습니다. 관객 창에 노트가 나타나지 않았고 종료 뒤 포커스가 돌아왔습니다. 수정된 OOXML은 대상 노트 부분 하나뿐이며, Impress에서 재저장해 Foloom으로 다시 열었습니다. |

## 가져온 PPTX, XLSX 필터·그림과 Word 잠금

| 작업 | 확인한 결과 |
| --- | --- |
| [PPTX 정적 미리보기 #372](https://github.com/qtaghdi/foloom/issues/372) | 가져온 도형과 텍스트 상자의 직접 채우기·테두리·텍스트·배경 RGB를 Chrome 캔버스·썸네일·발표 화면과 Impress PDF에서 비교했습니다. 회전과 테마 서식은 제한으로 표시했고, 읽기 후 내려받은 파일은 원본과 같습니다. |
| [XLSX 텍스트 필터 #364](https://github.com/qtaghdi/foloom/issues/364) | 표에서 Alpha·Gamma를 선택해 두 행만 남기고 필터를 해제했습니다. MCP 적용과 Chrome 실행 취소를 확인했고, Calc 재저장 파일을 Foloom에서 열어 선택값을 확인하고 지웠습니다. 정렬·크기 변경은 계속 추적합니다. |
| [XLSX 그림 삽입 #350](https://github.com/qtaghdi/foloom/issues/350) | Chrome에서 PNG를 B2에 삽입해 그리드 픽셀과 저장 사본을 확인했습니다. Calc 재저장 뒤 PNG와 기준 셀이 유지됐습니다. MCP는 별도 사본에 JPEG를 삽입했습니다. 이미 드로잉이 있는 시트는 거절했고 다른 시트의 드로잉을 보존했습니다. |
| [DOCX 콘텐츠 컨트롤 #301](https://github.com/qtaghdi/foloom/issues/301) | Chrome 390px 및 MCP에서 삭제만 잠긴 날짜·드롭다운을 저장하고 값 잠금의 쓰기 거절을 확인했습니다. Writer가 잠금·ID·값을 보존했으며 Foloom에서 다시 편집했습니다. |

## 표 정렬, 피벗, 내장 개체와 슬라이드 표현

| 작업 | 확인한 결과 |
| --- | --- |
| [XLSX 표 정렬과 범위 #364](https://github.com/qtaghdi/foloom/issues/364) | Chrome 390px에서 새 표를 A1:B4에서 A1:B5로 바꾸고 숫자 열을 정렬했습니다. 정렬된 레코드의 셀 서식, 표 밖 셀 및 다른 시트가 유지됐으며 실행 취소가 이전 순서를 복구했습니다. Calc 재저장은 정렬 상태를 보존했고, MCP에서 재저장한 표를 줄이고 내림차순으로 정렬했습니다. 원본과 거절된 요청의 바이트도 비교했습니다. |
| [XLSX 기본 차트와 그림 #350](https://github.com/qtaghdi/foloom/issues/350) | Chrome에서 선 차트 생성과 계열 재연결, 기존 드로잉에 PNG 추가, 중복 앵커 거절을 확인했습니다. Calc 재저장에 차트·그림이 모두 남았고, MCP에서 Calc 사본의 계열을 수정하고 별도 표본에 원형·다중 계열 막대 차트를 작성했습니다. |
| [XLSX 로컬 피벗 #365](https://github.com/qtaghdi/foloom/issues/365) | Chrome 390px에서 원본 범위와 행·열·값·필터를 선택해 합계 49의 보고서를 저장했습니다. MCP로 별도 개수 보고서의 4를 확인했습니다. Calc가 두 집계와 필터를 재저장했고, Foloom에서 원본 값을 수정한 뒤 Calc로 다시 열었을 때 합계가 57이 됐습니다. 원본 수정은 기존 피벗 XML을 바꾸지 않았습니다. 빈 대상의 숨김·높이 같은 기존 행 설정은 유지하고, 새 피벗에 의존하는 수식은 오래된 저장값을 지웁니다. |
| [DOCX 내장 Office 개체 #300](https://github.com/qtaghdi/foloom/issues/300) | Chrome 390px에서 저장된 래스터 미리보기와 XLSX 사본 다운로드를 확인했습니다. 동종 패키지의 아이콘 개체를 명시적으로 교체하고 MCP에서 실행 취소로 원본을 복구했습니다. Writer 재저장 뒤 교체한 셀 값과 네이티브 개체 속성이 유지됐습니다. Writer가 래스터를 EMF로 바꾼 경우도 첨부 사본을 다운로드할 수 있었습니다. |
| [PPTX 가져온 슬라이드 표현 #388](https://github.com/qtaghdi/foloom/issues/388) | Chrome 1440px·390px에서 혼합 글자 서식·정적 회전·이미지 자르기를 확인했습니다. 마스터와 레이아웃의 단색 배경은 Impress와 같은 RGB였습니다. 중첩 그룹의 위치와 자른 그림의 경계는 슬라이드 비율 0.01 이내에서 일치했고 그룹 쓰기는 거부됐습니다. 미리보기 및 MCP 읽기 중 원본과 다운로드 파일은 동일했습니다. |
| [DOCX Writer 차트 #381](https://github.com/qtaghdi/foloom/issues/381) | Writer가 재저장한 계열의 내부 참조와 저장된 수치를 Chrome에서 읽기 전용으로 표시했습니다. 내장 셀 위치를 확인할 수 없는 참조는 쓰기를 거절하고 원본을 유지합니다. |

## 피벗 갱신, 참조 목록, 날짜 및 테마

| 작업 | 확인한 결과 |
| --- | --- |
| [XLSX 같은 시트 참조 목록 #361](https://github.com/qtaghdi/foloom/issues/361) | Chrome 390px에서 A2:A4에 H2:H4를 연결하고 목록에 있는 값과 없는 값을 각각 검사했습니다. Calc 사본의 절대 주소와 값이 유지됐습니다. MCP에서 원본 목록과 대상 입력을 한 번에 바꾸고 삭제된 선택을 거부했습니다. Calc가 목록에 덧붙이는 기본 연산자와 두 번째 값은 확인한 형태만 허용합니다. |
| [XLSX 피벗 갱신 #365](https://github.com/qtaghdi/foloom/issues/365) | Chrome 390px과 MCP에서 새로 만든 보고서를 갱신해 새 그룹과 합계 57을 확인했고 Calc에서 재저장했습니다. 관련 없는 패키지, 확인되지 않은 보고서 및 원본을 보호합니다. 의존 수식의 이전 표시값과 오래된 브라우저 필드 선택도 검사했습니다. |
| [DOCX 날짜 #301](https://github.com/qtaghdi/foloom/issues/301) | Chrome과 MCP에서 `yyyy.MM.dd`와 `MM/dd/yyyy`를 생성하고 값을 수정했습니다. Writer 재저장에서 날짜·형식이 유지됐고 Foloom에서 수정과 실행 취소를 확인했습니다. |
| [PPTX 테마·마스터 #373 #388](https://github.com/qtaghdi/foloom/issues/373) | Impress와 Chrome에서 테마 색을 상속하는 배경을 확인했습니다. 등록된 마스터의 직접 단색 배경이나 단일 마스터의 테마 강조색을 바꾸면 상속하는 장에 반영됐고 직접 지정한 레이아웃은 유지됐습니다. Impress 재저장에서 색이 유지됐고 공유 테마 쓰기는 거부됐습니다. MCP에서 오래된 리비전·기존 색 불일치를 거부했으며 실행 취소로 원본을 복원했습니다. |

## 피벗 재배치, 마스터 제목 글꼴, 날짜 필드와 도형 그룹

| 작업 | 확인한 결과 |
| --- | --- |
| [XLSX 피벗 필드 재배치 #365](https://github.com/qtaghdi/foloom/issues/365) | Chrome 390px에서 기존 피벗의 행과 열을 바꾸고 필터를 제거해 개수 4를 확인했습니다. MCP에서 집계에 쓰는 숫자 열을 바꾸자 합계가 49에서 120으로 바뀌었습니다. Calc 재저장은 행·열·값·필터와 보고서 범위를 유지했습니다. Foloom은 대상 시트와 피벗 정의만 바꾸고 외부 편집기로 재작성된 피벗의 재배치를 거부했습니다. |
| [PPTX 마스터 제목 글꼴 #373](https://github.com/qtaghdi/foloom/issues/373) | Chrome에서 마스터 제목 글꼴을 변경하고 실행 취소·다시 실행·다운로드를 확인했습니다. MCP는 대상과 현재 값을 확인하고 불일치하면 거부합니다. Impress는 글꼴을 상속하는 제목에 반영했고, 독립적으로 글꼴이 지정된 제목과 본문은 유지됐습니다. 마스터 XML의 기존 글꼴 속성만 변경했습니다. |
| [DOCX 날짜 필드 #95](https://github.com/qtaghdi/foloom/issues/95) | Chrome 390px에서 점으로 구분한 날짜 필드를 추가하고 기존 월/일/년 필드를 같은 서식으로 갱신했습니다. MCP에서 알 수 없는 형식을 거부했고 파일은 바뀌지 않았습니다. Writer는 별도 DOCX에 두 필드를 복합 구조로 다시 저장했고 날짜 표시를 유지했습니다. Foloom의 표시 갱신은 지원하는 단순 구조에 적용합니다. |
| [DOCX Word 도형 그룹 #298](https://github.com/qtaghdi/foloom/issues/298) | Chrome 390px과 MCP에서 중첩 도형·텍스트·앵커 정보를 읽었습니다. 주변 문장만 수정하면 원본 DrawingML과 VML은 바뀌지 않고 그룹 편집 요청을 거부합니다. Writer 재저장은 그룹·문구·감싸기·테마 참조를 유지했고 좌표, 식별자와 대체 표현 일부를 재작성했습니다. |

## 통합 후보의 편집과 조판

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX Writer 조판 #90](https://github.com/qtaghdi/foloom/issues/90) | Chrome 390px의 인쇄 도구와 `print-docx`로 혼합 Letter 문서를 출력했습니다. PDF는 612×792pt와 792×612pt 두 쪽으로 나뉘고, 공통 머리글과 `1 / 2`, `2 / 2` 바닥글을 표시했습니다. 리비전·원본과 별도 출력, 잘못된 입력 및 외부 필드 거절을 확인했습니다. |
| [DOCX Writer 복합 날짜 필드 #95](https://github.com/qtaghdi/foloom/issues/95) | Writer가 다시 저장한 두 필드 중 선택한 값을 Chrome과 MCP로 갱신했습니다. OOXML 필드 명령과 서식 및 다른 패키지 부분은 같았습니다. Writer가 사본을 다시 저장했고 Foloom에서 열었습니다. 잠금과 다른 코드는 쓰기를 지원하지 않습니다. |
| [DOCX 선·사각형·텍스트 상자 #298](https://github.com/qtaghdi/foloom/issues/298) | Chrome 390px에서 기본 인라인 선을 120×36pt에서 162×48pt로 바꾸고 삭제했습니다. 실행 취소는 두 단계에서 각각 이전 DOCX 바이트를 복원했습니다. 지원 부동 선·사각형을 오른쪽으로 22pt, 아래로 14pt 옮긴 뒤 Writer PDF에서 실제 위치를 비교했습니다. Writer 재저장 시 사각형 위치는 유지됐고 선은 세로 0.05pt를 정규화했습니다. Writer가 작성한 다른 대체 표현과 도형 그룹은 읽기 전용으로 보존합니다. |
| [PPTX 자리 표시자와 레이아웃 #373](https://github.com/qtaghdi/foloom/issues/373) | Chrome 390px·1024px와 MCP에서 생성·편집·실행 취소를 확인했습니다. 호환되는 레이아웃으로 바꾼 장은 관계만 변경됐으며, Impress에서 공통 제목 위치·노트는 유지되고 상속 본문 위치는 108pt 오른쪽, 90pt 아래로 이동했습니다. Impress가 저장 시 중복 인덱스로 정규화한 파일에는 추가 레이아웃 전환을 제공하지 않습니다. |
| [PPTX 마스터 공통 문구 #373](https://github.com/qtaghdi/foloom/issues/373) | Chrome 390px·1024px와 MCP에서 마스터의 단일 공통 문구를 수정했습니다. 네 장 중 마스터 도형을 표시한 두 장만 바뀌고 슬라이드·레이아웃에서 도형을 숨긴 두 장은 Impress에서 픽셀 단위로 같았습니다. Impress 재저장은 해당 문구를 레이아웃으로 옮겼고, 다시 열었을 때 네 장의 표시 차이와 노트가 유지됐습니다. |
| [XLSX 구조화 표와 복수 피벗 #365](https://github.com/qtaghdi/foloom/issues/365) | Chrome에서 표를 원본으로 독립 피벗을 만들고 표 끝 행을 늘렸습니다. Calc가 Foloom 갱신 전에 합계 39→69를 계산했고 같은 문서의 고정 범위 피벗은 39로 유지됐습니다. MCP로 별도 보고서를 재배치하고 외부 Calc 피벗이 있는 문서에서도 원래 피벗 부분을 보존했습니다. Calc는 재저장 때 이름 기반 원본을 고정 주소로 바꾸었고 Foloom은 그 구조를 보존합니다. 표 범위를 바꾸면 의존 구조화 수식의 이전 계산값을 지우고 수식은 유지합니다. |
| [XLSX 그리드 X-10 #343](https://github.com/qtaghdi/foloom/issues/343) | macOS 26.7.3과 Chrome 158.0.8127.89, 패키지 `3c3c726bc844`에서 1280×900·1024×768·390×844로 검사했습니다. 키보드 입력, 시스템 클립보드 붙여넣기, 이력, 접근성 초점, 저장 상태와 사본 재열기를 확인했습니다. 390px는 브라우저 터치와 동작 감소를 사용했습니다. |

## 본문 편집과 네이티브 재저장

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX 구역과 단 나눔 #90](https://github.com/qtaghdi/foloom/issues/90) · [문단 분리 #83](https://github.com/qtaghdi/foloom/issues/83) | Chrome에서 다단의 단 나눔을 저장·제거하고 정확히 실행 취소했습니다. Writer PDF에서 다음 문구가 오른쪽 단으로 이동했습니다. 구역 마지막 문단을 Enter로 나눴을 때 저장 뒤 커서가 오른쪽 문단에 있고, Writer에서 가로·세로 두 구역과 공유 머리글, `1 / 2`와 `2 / 2`가 유지됐습니다. MCP의 오래된 리비전 요청도 거절했습니다. |
| [DOCX 상호 참조 #401](https://github.com/qtaghdi/foloom/issues/401) | Chrome 390px에서 Writer가 저장한 복합 필드의 북마크로 이동하고 REF의 표시값만 갱신했습니다. MCP에서 REF·PAGEREF 이름을 바꾸고 연결을 해제했습니다. Writer 재저장 뒤 이름 변경본의 필드와 연결을 해제한 사본의 문구가 유지됐습니다. MCP의 연속 실행 취소로 최초 파일 바이트가 복원됐습니다. |
| [DOCX 연속 문단 주석 #96](https://github.com/qtaghdi/foloom/issues/96) | Chrome 390px에서 세 문단의 일부를 뒤에서 앞으로 선택했습니다. 저장 뒤 첫 문단으로 이동했고 Writer 재저장 후에도 첫 문단과 마지막 문단의 주석 표지가 동일한 ID로 연결됐습니다. MCP는 오래된 요청을 거부했고 실행 취소로 원본을 복원했습니다. |
| [DOCX XML 바인딩 #301](https://github.com/qtaghdi/foloom/issues/301) | Chrome 1440px·390px와 MCP가 확인된 평문 컨트롤의 텍스트와 XML 저장소 값을 함께 수정했습니다. Writer가 재저장한 사본에서 ID, 삭제 잠금, 연결 값과 별도 노드를 유지했고 폴룸에서 다시 편집했습니다. Foloom은 본문과 대상 XML 외의 부분을 변경하지 않았습니다. |
| [DOCX 두 탭의 커서 복원 #85](https://github.com/qtaghdi/foloom/issues/85) | Chrome 1024px에서 다른 탭이 이모지 앞뒤의 run 경계를 바꿔 저장해도 동일한 Word 문단 ID와 텍스트가 확인되면 원래 글자 사이로 커서를 복원했습니다. 내용이 바뀐 문단을 같은 오프셋으로 연결하지 않습니다. |
| [DOCX 가져온 문단·글자 스타일 #87](https://github.com/qtaghdi/foloom/issues/87) | Chrome 390px·800px·1200px에서 라틴·동아시아 글꼴을 독립 변경하고 상속·글자 스타일·직접 서식을 확인했습니다. 저장은 스타일 part만 변경했고, Writer가 따로 저장한 사본을 Foloom에서 다시 열어 글꼴 적용을 재확인했습니다. |
| [DOCX 표 안 그림과 캡션 #92](https://github.com/qtaghdi/foloom/issues/92) | Chrome 390px에서 같은 셀의 그림과 번호 캡션을 함께 옮기고 다운로드·재열기·실행 취소를 확인했습니다. MCP는 오래된 요청과 셀 경계를 넘는 이동을 거부했습니다. Writer 재저장에서 그림·캡션 순서가 유지됐습니다. |
| [DOCX 소수점 탭 #89](https://github.com/qtaghdi/foloom/issues/89) | Chrome 영문 1024px와 독문 390px에서 숫자의 소수점과 정수 뒤 단위를 기준으로 맞췄습니다. Writer 재저장에서 여섯 탭 설정과 비교한 네 정렬 위치가 그대로였습니다. |
| [DOCX 반복 컨트롤 #301](https://github.com/qtaghdi/foloom/issues/301) | Chrome 1440px·390px와 MCP에서 연결 없는 평문 항목을 편집·복제·삭제했습니다. Foloom은 기존 ID, 새 항목의 고유 ID와 서식을 유지했고, 실행 취소 세 번으로 원본을 복원했습니다. Writer 재저장은 텍스트를 보존하고 반복 모형 표식을 제거했습니다. |
| [Calc·Impress 재저장 QA #343 #347](https://github.com/qtaghdi/foloom/blob/main/docs/office-native-qa.md) | LibreOfficeDev 26.8에서 피벗 합계와 수식 캐시, 목록과 조건부 규칙, 슬라이드 순서·도형·이미지와 관계 보존을 실제 네이티브 사본에서 회귀 검사했습니다. 활성화된 Office 앱과 대상 호스트의 검증 절차를 기록했습니다. |

## 추가 DOCX 호환성 검증

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX Writer 차트 #381](https://github.com/qtaghdi/foloom/issues/381) | Chrome 1024px·390px에서 제목이 있는 차트와 없는 차트의 저장된 계열과 읽기 전용 이유를 표시했습니다. Writer가 서로 다른 두 원본 셀 범위를 같은 내부 참조로 바꾸는 경우를 재현했습니다. MCP의 모호한 값 쓰기는 리비전과 파일을 변경하지 않고 거부했습니다. 명시적 원본 주소가 있는 대조본의 값 변경은 정확한 차트 캐시와 XLSX 셀만 바꾸었고, Writer 재저장에서도 그 값과 내장 XLSX를 유지했습니다. |
| [DOCX SmartArt #299](https://github.com/qtaghdi/foloom/issues/299) | Word에서 만든 Basic Process와 Hierarchy의 검증된 관계를 Chrome 1440px·390px와 MCP에서 각각 순서와 계층으로 표시했습니다. Writer가 다시 저장하고 PDF로 렌더링한 사본도 확인했습니다. 검증되지 않은 연결은 평면 목록으로 표시합니다. Basic Process의 지원 글자를 Chrome과 MCP에서 수정하면 의미 데이터와 캐시 도형의 텍스트만 함께 바뀝니다. Writer PDF와 재저장 사본은 새 텍스트를 표시했고 실행 취소로 원본 바이트가 복원됐습니다. |
| [DOCX 스타일과 번호 수준 #89](https://github.com/qtaghdi/foloom/issues/89) | Chrome 390px·800px·1200px와 MCP에서 상속된 목록 ID와 직접 단계가 조합된 항목을 `2.1.`로 확인했습니다. 번호 해제와 나머지 항목을 포함한 아홉 줄의 번호가 Writer 재저장·PDF에서 일치했습니다. Foloom은 편집 대상 본문만 수정했고 실행 취소로 정확한 원본을 복원했습니다. |
| [DOCX 홀짝 구역 #90](https://github.com/qtaghdi/foloom/issues/90) | 번호를 7 또는 8에서 다시 시작할 때 Chrome 390px·1024px와 Writer의 실제 물리적 쪽을 비교했습니다. 명시적 홀짝 경계에 필요한 빈 쪽과 본문 순서가 일치했습니다. 기존 CLI PDF에서 빠지던 빈 2쪽을 그대로 보존하도록 수정했습니다. 미리보기의 머리글은 설정된 번호를 사용하고, Writer PDF의 홀짝 머리글은 Writer의 조판을 따릅니다. |

## 본문 편집의 후속 호환성

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX 쪽·단 나눔 유지 #405](https://github.com/qtaghdi/foloom/issues/405) | Chrome 390px·1024px에서 문단을 분리하고 오른쪽에 원래 나눔과 커서를 유지했습니다. 저장·재열기와 실행 취소의 정확한 원본 복원을 확인했고, MCP는 이전 리비전을 거절했습니다. Writer PDF와 재저장 뒤 PDF에서도 뒤쪽 문구가 같은 2쪽 또는 2단 x=324.1pt에 놓였습니다. |
| [DOCX Writer 목차 #95](https://github.com/qtaghdi/foloom/issues/95) | Writer가 문서 파트로 변환한 한 문단 평문 목차를 Chrome 390px·1200px와 MCP에서 갱신·저장·실행 취소했습니다. Writer 재저장으로 캐시와 필드 코드를 확인했고, Chrome 800px로 그 사본을 열어 목차 뒤 북마크 이동을 확인했습니다. 잠금 범위와 구역·북마크 위치도 검사했습니다. 여러 문단·링크·쪽 번호 필드로 구성된 목차는 편집 대상에서 제외됩니다. |
| [DOCX Writer 그림 위치 #92](https://github.com/qtaghdi/foloom/issues/92) | Chrome 1024px·390px와 MCP에서 원래 가로 위치 50pt를 각각 100·65·80pt로 바꿨습니다. 세로 25pt, 감싸기·그림·관계는 유지됐습니다. Writer 재저장 PDF에서도 그림의 x만 이동했고 y=609.6pt와 주변 본문은 그대로였습니다. 실행 취소와 지원 범위를 넘는 요청 거절도 확인했습니다. |

## 작성과 검토의 추가 검증

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX AI 변경 위치 #409](https://github.com/qtaghdi/foloom/issues/409) | 이전 빌드는 문단 분리 뒤 왼쪽 조각으로 이동했습니다. Chrome과 실제 MCP에서 같은 변경을 재현했습니다. 수정한 빌드는 문단 전체를 옮기면 새 위치로 이동하고, 나눈 뒤에는 기록은 유지하되 이전 이동 버튼을 숨겼습니다. 활동 목록의 전후 본문 분리와 만료, Writer에 다시 저장된 네 문단을 확인했습니다. |
| [DOCX 글자 서식 변경 추적 #96](https://github.com/qtaghdi/foloom/issues/96) | Chrome의 기울임과 MCP의 밑줄·취소선 기록을 저장했습니다. 수락과 거절, 작성자와 시간, 관련 없는 서식의 보존, 오래된 리비전과 바이트 단위 실행 취소를 확인했습니다. Writer 재저장 뒤 새 속성과 변경 기록이 남았습니다. |
| [DOCX 연속·다음 단 구역 #90](https://github.com/qtaghdi/foloom/issues/90) | 단일 단의 같은 용지에서 연속 구역은 같은 쪽, 다음 단 구역은 다음 쪽으로 표시했습니다. Chrome 390px·1024px와 Writer PDF에서 뒤따르는 홀수·짝수 구역의 빈 쪽이 일치했습니다. Writer는 다음 단 구역을 다음 쪽 유형으로 정규화했고 Foloom은 저장할 때 선택한 원래 속성을 보존했습니다. |
| [DOCX 스타일 연결 번호 #89](https://github.com/qtaghdi/foloom/issues/89) | 한 상위 항목의 마지막 하위 항목을 Chrome·MCP로 1.7과 1.8에서 재시작했습니다. 별도의 다음 상위·하위 번호와 기존 스타일은 유지했고 Writer가 재저장한 사본을 Foloom에서 다시 열어 번호를 비교했습니다. |
| [DOCX 반복 구역 작성 #301](https://github.com/qtaghdi/foloom/issues/301) | Chrome 1440px·390px와 MCP에서 제목과 초기 항목을 작성하고 새 항목을 재편집했습니다. 고유 ID·설정·원본 복원을 확인했습니다. Writer PDF와 재저장본에 문구는 남았고 반복 구역 표식은 제거됐습니다. |

## 조판과 작성의 교환 검증

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX 앞 쪽 나눔 #83](https://github.com/qtaghdi/foloom/issues/83) | Chrome 1024px·390px와 MCP에서 앞 쪽 나눔이 있는 문단을 분리했습니다. 기존 나눔과 왼쪽 ID를 보존하고 오른쪽은 같은 쪽에서 시작합니다. Writer PDF와 재저장본에서 둘째 쪽의 두 문단·기울임·가운데 정렬이 유지됐습니다. 잘못된 대상, 오래된 요청, 실행 취소를 확인했습니다. |
| [DOCX 입력 중 서식 #87](https://github.com/qtaghdi/foloom/issues/87) | Chrome 390px·1200px에서 문단 가운데의 서식 커서에 라틴 문자와 한글을 차례로 입력했습니다. 해당 글자에만 굵게가 적용됐고 양옆 run, 글꼴·언어가 유지됐습니다. Chrome과 MCP의 저장 결과가 같았으며 Writer 재저장 뒤 Chrome 800px에서도 재확인했습니다. |
| [DOCX 그림 세로 위치 #92](https://github.com/qtaghdi/foloom/issues/92) | Chrome 1024px·390px와 MCP에서 Writer 그림의 세로 좌표와 위쪽 감싸기 간격을 함께 조정했습니다. Writer PDF에서 그림과 뒤 문단이 20pt 이동했고 가로 위치·크기·앞 문단은 유지됐습니다. Writer는 0을 1트윕으로 반올림했고 사본은 다시 편집할 수 있었습니다. |
| [DOCX 분리된 Word 참조 #412](https://github.com/qtaghdi/foloom/issues/412) | Word 문서 사양에 맞춘 분리 명령, 가져온 숨은 북마크와 `MERGEFORMAT`을 Chrome 390px 및 실제 MCP로 갱신·변경·연결 해제했습니다. Foloom 저장은 명령 조각, 하이퍼링크 유무, 기울임과 페이지 값을 유지했습니다. Writer가 재저장한 원본·편집본은 캐시 값과 대상을 유지하면서 명령을 합치고 링크를 추가하고 기울임과 스위치를 제거했습니다. |

## Writer·Calc 재저장 뒤 편집 검증

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX 혼합 서식 구역 경계 #83](https://github.com/qtaghdi/foloom/issues/83) · [구역 조판 #90](https://github.com/qtaghdi/foloom/issues/90) | Chrome 1024px·390px에서 기울임 run 중간을 나누고 오른쪽 시작에 커서를 복원했습니다. MCP에서 마지막 밑줄 run의 분리, 잘못된 요청 거부, 원본 바이트 복원을 확인했습니다. Writer 재저장본은 세로·가로 두 쪽, 공유 머리글, 쪽 번호와 각 글자 서식을 유지했습니다. |
| [DOCX 링크가 있는 Writer 목차 #95](https://github.com/qtaghdi/foloom/issues/95) | Writer에서 생성된 두 쪽 합성 DOCX의 제목을 바꿨습니다. Chrome 1200px·390px와 MCP로 목차 제목만 갱신했고, 코드·링크·항목 순서·기존 쪽 번호 1과 2는 유지했습니다. Writer 재저장본과 PDF에서도 새 제목과 두 쪽을 확인했습니다. 기존 리비전 재시도와 두 차례의 바이트 단위 실행 취소를 확인했습니다. |
| [DOCX Word 확인란 #301](https://github.com/qtaghdi/foloom/issues/301) | Chrome 1440px·390px와 MCP에서 확인란을 작성하고 선택 상태를 바꿨습니다. Writer에서 각각 표시·재저장했고 사본을 Foloom에서 다시 편집했습니다. 상태와 표시 기호만 변경됐고 원본 ID, 글자 속성, 기타 패키지 파트와 실행 취소를 확인했습니다. |
| [XLSX 입력 규칙 #361](https://github.com/qtaghdi/foloom/issues/361) | Calc가 다시 저장하며 추가한 미사용 두 번째 값 0이 있어도 리터럴 드롭다운과 단일 값 숫자 제한을 검사했습니다. 허용·거절 값, 아포스트로피와 리터럴 `&copy;` 보존, 인접 규칙과 조건부 서식의 순서, 바이트 단위 실행 취소를 대조했습니다. |
| [XLSX 피벗 #365](https://github.com/qtaghdi/foloom/issues/365) | Calc에서 재저장한 문서의 기존 피벗과 캐시는 그대로 유지했습니다. 새 Foloom 피벗을 추가해 집계를 69에서 70으로 갱신했고 Calc로 다시 저장해 70을 확인했습니다. 가져온 피벗의 직접 갱신과 재구성 요청은 거절했습니다. |
| [레거시 PPT 가져오기](../ppt-import.md) | 발표자 노트가 있는 2장과 이미지가 있는 3장 합성 자료를 각각 PPT로 만들고, Foloom 패키지에서 PPTX로 가져왔습니다. Impress 재저장 후 슬라이드 순서, 한글 제목과 이미지 바이트가 유지됐습니다. MCP에서 가져온 노트를 편집하고 오래된 요청 거부와 원본 바이트 복원을 확인했습니다. Impress 사본에도 새 노트가 남았습니다. |

## 구역 병합과 네이티브 개체 편집

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX 구역 끝 병합 #418](https://github.com/qtaghdi/foloom/issues/418) | Chrome 1024px·390px에서 Backspace로 인접한 혼합 서식 문단을 병합했습니다. 저장 뒤 기존 연결 지점에서 이어 썼고 실행 취소와 재열기를 확인했습니다. MCP는 잘못된 대상, 예상 텍스트가 다른 요청과 오래된 리비전을 거절했습니다. Writer PDF와 재저장본은 글자 서식, 용지 방향, 공유 머리글과 쪽 번호를 유지했습니다. |
| [DOCX Basic Process #299](https://github.com/qtaghdi/foloom/issues/299) | Word와 Writer에서 저장한 기존 SmartArt를 Chrome·MCP로 열어 끝 단계를 추가하거나 삭제했습니다. 단계가 7·8·9개인 결과는 Writer PDF에서 벡터 도형과 화살표로 표시됐습니다. 재저장본에는 그래프 데이터, 그림 캐시, 관계와 기존 식별자가 유지됐으며 Foloom에서 다시 편집했습니다. 새 개체 작성과 활성화된 Word 직접 검증은 남습니다. |
| [DOCX 검토 기록 #96](https://github.com/qtaghdi/foloom/issues/96) | MCP 초기화 안내와 설치 스킬에서 본문·주석을 파일 데이터로 다룹니다. 인증된 문서 스냅샷에는 주석이 표시되고, 저장·실행 취소·다시 실행 및 주석 활동 이벤트에서는 본문·주석·인증 토큰이 노출되지 않았습니다. 두 이전 설치 스킬의 업그레이드·백업과 사용자 수정본 보존을 확인했습니다. |
| [XLSX 기존 고정 범위 피벗 #365](https://github.com/qtaghdi/foloom/issues/365) | Calc가 저장한 지원 합계 보고서의 기존 결과 셀과 해당 숫자 캐시만 갱신했습니다. Chrome·MCP와 Calc 재저장에서 합계가 69에서 70으로 바뀌었고 독립 개수 보고서의 2와 나머지 파트가 유지됐습니다. 그룹·필터·공유 캐시·재구성은 보호합니다. |

## 구역 선택과 문서 작성

| 작업 | 확인한 결과 |
| --- | --- |
| [구역 도구 선택 #421](https://github.com/qtaghdi/foloom/issues/421) | Chrome 1200px·390px로 구역 2의 머리글을 작성하고 다음 저장에서 이전 구역에 연결했습니다. 용지 도구에서도 구역 2의 방향을 연달아 변경했고 구역 1은 유지됐습니다. 저장 때 최신 구역 ID를 사용하며 문서나 구역 범위 변경에는 선택을 초기화합니다. 390px 저장본의 Writer PDF에서 다섯 쪽의 머리글과 바닥글을 대조했습니다. |
| [번호 목록 이동 #89](https://github.com/qtaghdi/foloom/issues/89) | Chrome 1440px 도구와 390px Alt+Shift+↑로 두 상위 항목과 하위를 역방향 선택해 함께 옮겼습니다. 선택, 순서, 상속 스타일과 별도 목록의 10번을 보존했습니다. MCP는 오래된 요청을 파일 변경 없이 거절했고 저장본은 문서 본문 파트만 바뀌었습니다. Writer 재저장과 PDF에서도 1·1.1, 2·2.1, 3·3.1, 4와 별도 10을 확인했습니다. |
| [SmartArt 신규 작성 #299](https://github.com/qtaghdi/foloom/issues/299) | 빈 DOCX에 Basic Process를 넣고 Chrome 1440px·390px와 MCP에서 문구 수정, 마지막 단계 추가·삭제, 실행 취소를 확인했습니다. Writer에서 2·3·12단계의 색과 문구, 네이티브 파트와 재저장본의 Foloom 재열기를 확인했습니다. Mac Word 16.115.2가 2·12단계와 한글·긴 문구를 읽고 SmartArt로 표시했습니다. Word 직접 편집과 재저장은 남습니다. |
| [XLSX 정의 이름 드롭다운 #361](https://github.com/qtaghdi/foloom/issues/361) | Calc가 저장한 이름을 읽어 다른 시트의 로컬 열을 목록으로 표시했습니다. 쉼표가 있는 항목, 원본 변경 뒤 유효한 선택, 잘못된 입력 거절, 규칙 대상 변경, XLSX 다운로드·재열기에서 값과 관계를 확인했습니다. MCP는 원본과 대상 변경을 한 배치의 최종 값으로 검증했습니다. Excel 직접 편집은 남습니다. |

## 문서 구조와 피벗 개수 집계

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX 목차 PAGEREF #95](https://github.com/qtaghdi/foloom/issues/95) | Writer에서 만든 두 쪽짜리 파일에 각 목차 링크와 같은 북마크를 가리키는 PAGEREF를 넣었습니다. Chrome 1200px·390px와 MCP에서 본문 제목 수정, 목차 제목 갱신, 기존 1·2쪽 유지와 연속 실행 취소를 확인했습니다. 필드 명령·기존 결과·링크는 바뀌지 않았습니다. Writer 재저장본의 PDF와 Mac Word 16.115.2에서 갱신한 제목과 기존 쪽 번호를 확인했습니다. 다른 북마크를 가리키거나 잠긴 필드는 파일 변경 없이 거절했습니다. |
| [DOCX 번호 목록 배치 #89](https://github.com/qtaghdi/foloom/issues/89) | Chrome 1440px·390px와 Writer PDF를 비교해 왼쪽·가운데·오른쪽 번호 기준점, 명시적 첫 줄 탭, 줄바꿈 들여쓰기 위치와 문단의 직접 설정을 확인했습니다. Chrome과 MCP의 본문 편집은 번호 정의와 스타일 part를 보존했고 실행 취소로 원본 바이트를 복구했습니다. |
| [DOCX 수식 삭제 #97](https://github.com/qtaghdi/foloom/issues/97) | Chrome 1440px·390px와 MCP에서 분수·제곱근·행렬·중첩 수식 네 개를 각각 선택해 삭제했습니다. 주변 문구 및 서식, 보호 수식과 다른 DOCX 파트를 확인했습니다. 실행 취소로 원본 바이트를 복구했고 Writer PDF와 재저장본에는 보호 수식 한 개와 주변 문구가 유지됐습니다. |
| [XLSX 피벗 Count #365](https://github.com/qtaghdi/foloom/issues/365) | Chrome 1160px·390px와 MCP에서 Count→Sum→Count와 집계 새로 고침을 확인했습니다. 문자열·숫자 0·false를 각각 하나로 세고 빈 셀은 제외했으며, 값이 모두 빈 그룹은 유지했습니다. 다운로드와 Calc 재저장본에서 Count 4와 별도 Sum 27을 확인했습니다. |
| [DOCX 같은 문서의 목록 붙여넣기 #89](https://github.com/qtaghdi/foloom/issues/89) | Chrome 1440px·390px에서 같은 문서의 두 목록 항목과 하위를 키보드로 복사해 일반 문단 앞에 붙였습니다. 원래 문단 ID·스타일·번호 정의를 유지하고 새 ID를 발급했습니다. 부분 선택과 보호 경계는 기본 붙여넣기로 처리했습니다. Writer 재저장본에서 앞의 복사본은 1·1.1과 2·2.1, 원래 목록은 3–6, 별도 목록은 10을 유지했고 실행 취소로 원본 바이트를 복구했습니다. |
| [DOCX 인라인 SmartArt 삭제 #97 #299](https://github.com/qtaghdi/foloom/issues/97) | Word 원본과 Writer 재저장본의 인라인 Basic Process를 Chrome 1440px·390px와 MCP에서 선택해 삭제했습니다. 본문에서 선택한 배치만 제거했고 주변 서식과 원본 다이어그램 파트 및 관계는 유지했습니다. Writer PDF와 재열기에서 개체는 사라지고 주변 글자는 유지됐습니다. 다른 배치가 같은 파트를 가리키거나 잠긴 경우 보호하며, 실행 취소로 원본 바이트를 복구했습니다. |
| [XLSX 기존 Calc의 Count 새로 고침 #365](https://github.com/qtaghdi/foloom/issues/365) | Calc가 만든 독립 고정 범위 개수 피벗을 Chrome과 MCP에서 새로 고쳤습니다. 기존 캐시에 있는 문자열과 빈 값이 바뀔 때 Count가 3→4→3이 됐고 별도 Sum 39와 빈 그룹의 표시를 유지했습니다. 해당 보고서와 레코드의 필요한 값만 바뀌었으며 Calc 재저장에서 다시 확인했습니다. 공유 캐시·새 캐시 값·수식 입력은 보호했습니다. |
| [DOCX 페이지 번호 미리보기 #90](https://github.com/qtaghdi/foloom/issues/90) | Chrome 1200px·390px에서 구역 1의 3·4·5와 구역 2의 vii·viii를 표시했습니다. 구역 2를 알파벳 27에서 시작하도록 바꾸자 AA·BB가 표시됐고 저장·재열기·정확한 실행 취소를 확인했습니다. Writer 재저장 PDF에서 같은 쪽 번호와 첫 쪽·홀짝 바닥글이 유지됐습니다. Writer가 조판하는 전체 쪽 수는 브라우저의 명시적 쪽 묶음과 다를 수 있어 NUMPAGES 위치를 별도로 표시합니다. |

## 서식 초안, 표 그림 참조와 SmartArt 이동

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX 글자 스타일과 직접 서식 #87](https://github.com/qtaghdi/foloom/issues/87) | Writer가 재저장한 문서의 일부 글자에 스타일을 적용하거나 제거하고 같은 초안에서 직접 서식을 지웠습니다. Chrome 1440px·390px에서 저장값에 스타일 적용과 제거가 모두 남았으며, 이어 쓴 영문과 새 문단의 한글에도 선택한 스타일이 적용됐습니다. Writer 재저장과 PDF에서 글꼴·기울임 및 주변 run을 확인했고 실행 취소로 원본을 복구했습니다. |
| [DOCX 표 셀 그림 번호 #92 #95](https://github.com/qtaghdi/foloom/issues/92) | Chrome 1200px·390px에서 본문 REF를 작성하고 링크로 표 셀의 캡션에 이동했습니다. MCP에서 그림과 캡션을 같은 셀의 인접 문단 너머로 옮기고 그 앞에 다른 캡션을 삽입해 본문 참조가 1에서 2로 바뀜을 확인했습니다. Writer PDF에 번호 2가 표시됐고, 재저장하며 필드를 분리하고 북마크 ID를 재할당한 사본에서도 Chrome·MCP가 같은 캡션을 찾았습니다. |
| [DOCX 표 셀 그림 목록 #95](https://github.com/qtaghdi/foloom/issues/95) | 지원 표 셀의 그림 캡션을 Chrome 1200px·390px에서 목록에 추가하고 재열었습니다. MCP에서 문서 앞에 그림 캡션을 하나 추가한 뒤 목록을 갱신해 1·2가 문서 순서대로 표시됐습니다. Writer 재저장 PDF에서 두 항목과 번호를 확인했습니다. 이전 요청과 병합 셀 거절, 실행 취소의 원본 바이트를 확인했습니다. |
| [DOCX 인라인 SmartArt 이동 #97 #299](https://github.com/qtaghdi/foloom/issues/97) | Word 원본과 Writer 재저장본에서 지원하는 인라인 Basic Process 전용 문단을 Chrome·MCP로 위아래 옮겼습니다. 파트와 관계, 문단 속성, 인접 서식, 8단계와 실행 취소의 원본 바이트를 확인했습니다. Writer PDF의 단계 위치와 재저장본을 비교했습니다. |
| [DOCX 본문 구조 이력의 선택 #83 #85](https://github.com/qtaghdi/foloom/issues/85) | Chrome 1440px·390px에서 혼합 서식 본문 문단을 나눈 뒤 저장 이력을 오갈 때 역방향 선택을 유지했습니다. Backspace 병합의 실행 취소·다시 실행 뒤 동일한 내용의 두 한글 run 중 둘째 run에 커서가 남았고 그 자리에서 이어 썼습니다. 네 파일을 Writer에서 재저장하고 Foloom에서 다시 열어 서식을 비교했습니다. 실행 취소는 원본 바이트를 복구했습니다. |
| [XLSX 가로 드롭다운 #361](https://github.com/qtaghdi/foloom/issues/361) | Chrome 1160px·390px에서 같은 시트의 한 행과 다른 시트의 이름이 가리키는 한 행을 사용했습니다. 메뉴는 왼쪽에서 오른쪽으로 옵션을 표시했고, 쉼표가 든 값과 별도로 수정한 가로 원본의 새 값을 선택·저장했습니다. Calc 저장으로 만든 입력과 MCP, 범위·이름 보존 및 원자적인 거절 경로를 비교했습니다. |

## Word 격자, Writer 목록과 SmartArt 크기

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX Word의 기본 문서 격자 #90](https://github.com/qtaghdi/foloom/issues/90) | Word 문서의 유형 생략 격자, 명시적 기본 격자, 격자 없음이 Writer PDF에서 같은 본문 위치와 쪽 순서를 가졌습니다. Chrome 1440px·390px에서도 지원 연속 구역을 한 쪽에 표시했고, 실제 줄 격자는 보수적인 표시를 유지했습니다. 경계 저장은 원래 격자 XML을 유지했고 실행 취소는 원본 바이트를 복구했습니다. |
| [DOCX Writer 재저장 목록 #95](https://github.com/qtaghdi/foloom/issues/95) | Writer가 저장한 여러 run의 그림 목록을 Chrome 1200px·390px 및 MCP에서 갱신하고 재열었습니다. Writer에서 나눈 SEQ를 읽어 본문·셀의 제목과 1·2의 순서를 재구성했습니다. Writer PDF에 갱신한 제목이 나타났고 표 목록도 MCP에서 재갱신했습니다. 잠금 및 서로 다른 서식의 캐시는 보호하고 실행 취소로 원본을 복구했습니다. |
| [DOCX 인라인 SmartArt 비율 유지 크기 #97 #299](https://github.com/qtaghdi/foloom/issues/97) | Word 원본과 Writer 재저장본에서 Chrome 1440px·390px 및 MCP로 너비를 432pt에서 324pt로 조절했습니다. Writer PDF에서 모양과 글자·여백이 함께 줄고 8단계 내용과 화살표가 유지됐습니다. 원래 관계와 모델 ID를 보존하고 바이트 단위 실행 취소를 확인했습니다. Mac Word에서도 최종 파일을 네이티브 인라인 Basic Process로 열고 8단계 문구를 확인했습니다. |
| [XLSX 조건부 서식의 숫자 참조 #361](https://github.com/qtaghdi/foloom/issues/361) | Calc가 만든 숫자 비교 규칙의 같은 시트 절대 주소를 Chrome 1160px·390px 및 MCP에서 바꿨습니다. 원본 셀을 바꾸자 브라우저 표시도 달라졌으며 저장한 XLSX의 필드·우선순위·별도 DATE 규칙을 확인했습니다. 동적·외부·상대 참조와 잘못된 값은 거절했습니다. |

## LibreOffice 재편집과 문단 스타일

| 작업 | 확인한 결과 |
| --- | --- |
| [DOCX 쪽 번호 안내 #432](https://github.com/qtaghdi/foloom/issues/432) | Chrome 1200px·390px에서 목록 갱신 안내를 확인했습니다. 키보드로 갱신 버튼에 접근하면 설명이 연결됩니다. 두 쪽 DOCX의 페이지 나눔을 제거하니 PDF는 한 쪽이 됐지만 저장된 목차에는 둘째 항목이 여전히 2쪽이었습니다. 제목을 갱신하고 실행 취소로 각 저장 전 바이트를 복원했습니다. |
| [Writer 목차 다시 열기 #95](https://github.com/qtaghdi/foloom/issues/95) | Writer 26.8.3에서 문서 색인 전체를 갱신해 별도 DOCX를 저장했습니다. PDF와 OOXML에 두 항목이 모두 1쪽으로 표시됐습니다. 새로 생성된 제목 시작 북마크와 링크 도구 설명을 유지하며 Chrome·MCP로 둘째 제목을 다시 갱신했습니다. 갱신은 본문 XML의 목차 제목 텍스트만 바꿨고 두 번 실행 취소하면 최초 Writer 저장본의 바이트를 복원합니다. |
| [가져온 다음 문단 스타일 #87](https://github.com/qtaghdi/foloom/issues/87) | Writer에서 저장한 제목 끝에서 Enter를 눌렀을 때 Chrome 1440px·390px에서 14pt 제목에서 12pt 본문으로 전환했습니다. 저장·재열기·실행 취소와 다시 실행에서 제목은 유지됐습니다. MCP와 Writer 재저장본에서 새 문단의 스타일과 개요 제외를 확인했고, 중간 분리와 직접 서식 끝 run은 기존 분리 동작을 유지했습니다. |
| [Calc 개수 피벗 #365](https://github.com/qtaghdi/foloom/issues/365) | 실제 Calc가 저장한 독립 개수 피벗을 Chrome 1160px·390px와 MCP에서 새로 고쳤습니다. 숫자 `0`과 문자열 `"0"`은 서로 다른 인덱스를 유지했습니다. 소수 입력과 빈 값 변경 후 독립 합계 39, 스타일, 관계를 보존했고 Calc에서 다시 저장했습니다. 새 값 인덱스와 수식에 의존하는 논리값은 파일 변경 없이 거절했습니다. |
| [Impress 직접 편집 #347](https://github.com/qtaghdi/foloom/issues/347) | Impress 26.8.3에서 도형·사진의 위치와 크기를 바꾸고 글자 수정과 장의 추가·삭제를 수행했습니다. 저장본을 Foloom Chrome·MCP에서 다시 편집한 뒤 Impress PDF로 세 장의 순서와 개체를 확인했습니다. MCP에서 오래된 리비전을 거절했고 실행 취소 후 최초 Impress 저장본의 바이트를 복원했습니다. |
| [Mac Excel·PowerPoint 열기 #343 #347](https://github.com/qtaghdi/foloom/issues/343) | Excel 16.115.3에서 외부 링크를 업데이트하지 않고 합성 통합 문서와 시트를 열었습니다. PowerPoint 16.115.3에서 합성 슬라이드 두 장을 열었습니다. 두 앱 모두 Microsoft 365 활성화 안내와 비활성화된 저장 버튼이 표시됐습니다. 해당 앱의 직접 편집·재계산·재저장은 남습니다. |

## 본문 선택과 Writer 배치 재편집

| 작업 | 확인한 결과 |
| --- | --- |
| [여러 문단 분리 이력 #83 #85](https://github.com/qtaghdi/foloom/issues/83) | Chrome 1440·390px에서 한 문단을 두 번 나누고 저장한 뒤 편집 탭과 같은 문서를 연 탭에서 역방향 선택의 양끝을 복원했습니다. 복원 위치에서 다시 쓰고 저장했으며 Writer 재저장본의 한영 문구와 굵게·기울임을 확인했습니다. ID와 원본 바이트를 비교했고 복합 범위의 불확실한 선택은 보호했습니다. |
| [Writer 사각 감싸기 그림 #92](https://github.com/qtaghdi/foloom/issues/92) | Writer 26.8.3에서 직접 좌우 배치를 수정해 DOCX로 저장한 뒤 Foloom Chrome 1440·1024·390px와 MCP에서 다시 바꿨습니다. Writer PDF에서 수평 좌표가 72pt에서 396pt로 바뀌면서 그림 크기와 세로 위치가 같았고 본문이 반대편으로 흘렀습니다. 기존 그림·관계·앵커와 실행 취소 바이트를 비교했습니다. |
| [Writer 표시 제곱근 #97](https://github.com/qtaghdi/foloom/issues/97) | Writer가 표시 단락으로 감싼 제곱근을 Chrome 1440·390px와 MCP에서 바꿨습니다. 문단·정렬·다른 수식과 다른 패키지 파트를 유지했습니다. Writer가 다시 저장한 DOCX의 PDF에 제곱근 144가 표시됐고, 두 번의 실행 취소로 Chrome 원본 바이트를 복원했습니다. 여러 서식이 섞인 분수의 편집은 거절했습니다. |
| [Calc의 절대 셀 비교값 #435 #361](https://github.com/qtaghdi/foloom/issues/435) | Calc 저장본에서 Chrome으로 5~10을 벗어난 11을 거절하고 10을 저장했습니다. MCP에서 대상과 상한을 같은 배치에 넣자 최종값으로 검증해 한 리비전으로 저장했습니다. 원본이 값 없는 셀·텍스트·수식인 경우와 기존 규칙 제거를 거절했고, Calc로 다시 저장해 값·규칙·별도 서식을 비교했습니다. |
| [Codex CLI 실제 호스트 #343](https://github.com/qtaghdi/foloom/issues/343) | 실행별 설정으로 Foloom stdio에 연결했습니다. Chrome의 사람 편집과 Codex의 AI 변경이 각각 리비전을 하나씩 올렸으며 위치와 값을 Chrome에서 확인했습니다. 최초 리비전 쓰기는 파일을 바꾸지 않고 거절됐고 Calc 재저장에서 두 값이 유지됐습니다. Desktop 인라인 앱 검증은 남습니다. |

## XLSX 실제 호스트 승인과 대체 화면

[X-09 #343](https://github.com/qtaghdi/foloom/issues/343)의 후보 `11f29d8615f2`를
Codex App Server 0.171.0-alpha.13.2와 Claude Code 2.1.309에서 검증했습니다.
Codex에서 쓰기 승인을 한 번 거절하면 리비전과 파일 해시가 유지됐고 다음
요청을 한 번 허용하자 Chrome의 사람 저장 뒤 AI 저장이 같은 세션에서
리비전 3까지 이어졌습니다. 이전 리비전의 쓰기는 별도 승인 뒤에도 거절됐습니다.
Chrome의 인증·출처 경계와 Calc 재저장 뒤 값·굵게·수식 캐시를 확인했습니다.
별도 Claude Code 설정에서는 프로젝트 서버의 승인 대기와 승인 뒤 실제 도구
목록을 확인했습니다. Desktop 인라인 렌더링, Claude 편집과 Excel 직접 검증은
남습니다. [환경과 검증 결과](../office-native-qa.md#후보-11f29d8615f2의-실행-기록)

## 콘텐츠 컨트롤과 문서 검토

| 작업 | 확인한 결과 |
| --- | --- |
| [Writer 콘텐츠 컨트롤 #301](https://github.com/qtaghdi/foloom/issues/301) | Writer 26.8.3에서 작성한 날짜·드롭다운·체크박스의 값을 Chrome 1440·1024·390px와 MCP로 각각 수정했습니다. 고유 ID 여덟 개, 기존 이름·태그·모양·RGB·탭 순서를 유지했고 실행 취소로 원본을 복원했습니다. Writer 재저장본에서 값과 메타데이터를 확인했습니다. Mac Word 16.115.2가 드롭다운·날짜 역할과 세 저장값을 읽었으며 직접 편집·저장은 활성화가 필요했습니다. |
| [문서와 주석의 데이터 경계 #96](https://github.com/qtaghdi/foloom/issues/96) | 실제 Codex CLI에서 합성 본문과 주석을 읽기 작업으로 한 번 열었습니다. 모델은 문서 내용에 포함한 예제 편집 지시를 작업으로 실행하지 않았고 원본 해시가 일치했습니다. 별도로 추출한 패키지에서 새 주석을 저장한 스냅샷과 활동 이벤트를 비교했습니다. 이벤트에 본문·주석·인증 값이 포함되지 않았습니다. |
| [거절된 XLSX 입력 수정 #438 #361](https://github.com/qtaghdi/foloom/issues/438) | Chrome 1280·390px에서 Calc 입력 범위를 벗어난 11이 거절되고 기존 6으로 돌아오는 것을 확인했습니다. 다시 불러오지 않고 10으로 고쳐 한 번 저장했습니다. 조정 중 외부 파일 교체는 복구로 이동했고 다른 셀 초안은 보존했습니다. |
| [기존 PPT 가져오기](../ppt-import.md) | `95b7484b` macOS 패키지에서 기존 `.ppt` 두 편을 별도 `.pptx`로 가져왔습니다. 두 장의 노트와 세 장의 사진·순서를 MCP로 비교했고, 발표자 노트를 바꾼 사본을 Impress로 재저장했습니다. 오래된 리비전 쓰기를 거절했고 최초 PPT 해시는 그대로였습니다. |
| [문서 간 다단계 목록 #89](https://github.com/qtaghdi/foloom/issues/89) | Chrome 1440·390px에서 Writer가 저장한 번호 10·10.1·10.1.1·11과 표준 유니코드 글머리를 다른 DOCX로 옮겼습니다. 새 번호 정의를 만들면서 대상의 기존 27·28과 정의 바이트를 보존했습니다. 실행 취소는 정확한 원본을 복구했고 Writer PDF와 재저장본에서 계층과 본문 위치를 확인했습니다. 부분 목록이나 Writer 기호 글꼴 목록은 기본 서식으로 붙습니다. |
| [Calc 개수 피벗의 새 숫자 #365](https://github.com/qtaghdi/foloom/issues/365) | 가져온 독립 숫자 캐시에서 새 4.75가 두 원본 행의 같은 항목을 가리켰고 개수가 3에서 5로 바뀌었습니다. 이후 -2.5의 추가, 최소·최대·항목 수, 별도 합계 39 및 Calc 재저장을 확인했습니다. 다른 관계가 같은 캐시를 가리키거나 지원하지 않는 값은 거절했습니다. 실행 취소로 원본을 복원했습니다. |
| [Writer의 두 단·쪽 번호 #90](https://github.com/qtaghdi/foloom/issues/90) | Writer가 저장한 다섯 쪽에서 Chrome 1200·390px와 MCP로 첫 쪽·홀짝 머리글과 바닥글, 번호 3·4·5·Z·AA를 확인했습니다. 둘째 구역의 시작값과 형식을 바꾼 파일은 Writer PDF에서 3·4·5·28·29를 표시했습니다. 보호된 네이티브 바닥글 쓰기는 거절됐고, 저장은 본문 XML만 바꿨으며 실행 취소로 원본을 복원했습니다. 읽기 전용 Mac Word는 다섯 쪽과 머리글·바닥글 종류를 표시했습니다. 접근성의 필드 값은 저장된 기존 번호를 표시해 Word의 새 번호 갱신 증거로 사용하지 않았습니다. |

## XLSX 입력 정정 패키지 재검증

[#438](https://github.com/qtaghdi/foloom/issues/438)의 macOS arm64 릴리스 패키지은
`642700a6d6dcf6cc8111276a94d69c50d68a428e`에서 빌드했습니다. 합성 문서의 `QA!A2`는
정수 5~10을 허용합니다. Chrome 158.0.8127.89의 1280·390px 화면에서 각각 11을
거절한 뒤 저장된 6으로 복원했고, 페이지를 다시 열지 않고 10을 한 번 저장했습니다.
실제 외부 파일 교체 시 복구가 작동했습니다. 별도 Chrome 사례에서 거절 응답을
받기 전에 다른 셀의 편집을 시작했으며, 그 초안은 Enter를 누른 후에만 저장됐습니다.

LibreOffice Calc 26.8.0.0.alpha0로 내려받은 파일 두 개를 재저장했습니다.
재저장 전후로 `QA!A2=10`, 정수 제한 5~10, `QA!B2`의 값과 채우기 색이
일치했습니다. 두 화면에서 내려받은 파일과 두 재저장본은 각 단계에서 동일했습니다.

| 합성 사본 | SHA-256 |
| --- | --- |
| Calc에서 저장한 입력 | `a89c3322f74214eee716eaa8db7424a218d5b4b92b489bda3b333ed804192bc9` |
| Foloom 다운로드 | `e680279a66c1ee075eecb5f823dc87390eb63579c4f6ef4bdddab39faa462f2f` |
| Calc 재저장 | `94d7581c73b882c915b5ac161a40906436c4eebb96b1c4f6d4efe153d9739244` |

## Calc 개수 피벗의 새 텍스트

[피벗 #365](https://github.com/qtaghdi/foloom/issues/365)의 고정 범위 개수 보고서에서
두 원본 행에 한글·문장 부호를 포함하는 동일한 문자열을 넣었습니다. Chrome
1160·390px와 MCP로 새로 고쳐 개수 3→5와 독립 합계 39를 확인했습니다.
피벗의 결과 시트, 캐시 정의, 레코드만 변경됐으며 기존 인덱스와 혼합 캐시의
숫자 범위는 유지됐습니다. 이전 리비전의 쓰기를 거절했고 실행 취소로 정확한
원본을 복원했습니다. Calc 재저장본의 값과 캐시를 비교했습니다. Mac Excel
16.115.3은 저장본을 열어 집계값 5와 39를 표시했습니다. 기존 자동 복구 안내는
빈 통합 문서에서도 표시됐으며 새 파일에서 추가 복구 안내는 없었습니다.
Excel의 직접 새로 고침과 별도 저장·재열기는 활성화가 필요합니다.

## XLSX 셀 텍스트의 SpreadsheetML 표기

[셀 텍스트 #440](https://github.com/qtaghdi/foloom/issues/440)은 Chrome
1160·390px와 MCP의 직접 입력·붙여넣기·다운로드·다시 열기에서 확인했습니다.
입력한 `_x0041_`을 그대로 다시 읽었고 기존 셀의 실제 이스케이프는 원래
문자로 읽었습니다. 실행 취소·다시 실행으로 양쪽 바이트를 복원했고
인접 셀과 다른 OOXML 부분을 비교했습니다. Calc 재저장에서도 하나의 표기와
각자 밑줄을 갖는 연속 표기는 유지됐습니다. Calc 26.8 alpha는 두 표기가
밑줄을 공유하는 한 사례를 열 때는 보존했지만 다시 저장할 때 변경했습니다.
공식 안정판 Calc 26.8.3.1 macOS arm64에서도 일반 텍스트 다섯 표현에서
같은 결과를 재현했습니다. 합성 입력 해시는
`83fd006c8a8d289893b78b8ef0284644b61ddf64551afd7da5edda2d12c44d92`,
안정판 재저장본은 `e7310dbe39cdc424b41554a3bf5a23a391414e9c9b538fbfee976dcbb061b0f4`입니다.
[검증 범위](../office-native-qa.md)

## 표 참조, 표시 수식과 주석 문단 이동

| 이슈 | 재현 결과 |
| --- | --- |
| [표 번호 상호 참조 #95](https://github.com/qtaghdi/foloom/issues/95) | Writer가 저장한 분할 SEQ 표 번호를 Chrome 1440·390px에서 참조하고, 저장·재열기·캡션 탐색·실행 취소를 검증했습니다. Writer 재저장본은 SEQ·REF를 유지했으며 MCP가 같은 북마크를 재사용했습니다. Foloom은 별도 합성 파일의 오래된 캐시 99를 1로 갱신하고 분할 필드 명령을 유지했습니다. |
| [표시 수식 문단 #97](https://github.com/qtaghdi/foloom/issues/97) | Chrome 1280·1024·390px와 MCP에서 Writer의 전용 수식 문단을 이동하고 재열었습니다. 원본 수식 래퍼와 정렬, 주변 분수, 관계와 실행 취소를 확인했습니다. Writer 재저장과 PDF에서 이동한 수식의 위치와 왼쪽 정렬을 대조했습니다. |
| [주석 문단과 활동 위치 #96](https://github.com/qtaghdi/foloom/issues/96) | Chrome 1440·390px에서 주석이 속한 문단을 이동하고, 저장·재열기 뒤 검토 패널에서 주석으로 이동하고 실행 취소했습니다. 별도 1280px 흐름에서 실제 MCP 편집의 활동 표시가 ID를 가진 새 문단 위치를 따라갔습니다. Writer 재저장본의 주석 ID·범위·문구를 확인했습니다. 여러 문단에 걸친 주석과 위험한 경계는 보호합니다. |

## 기존 용지, 스타일 탭과 그림 배치

| 이슈 | 재현 결과 |
| --- | --- |
| [3단 문서의 용지 폭 #90](https://github.com/qtaghdi/foloom/issues/90) | Writer 26.8.3.1에서 저장한 합성 DOCX는 3단·간격 2400 트윕이었습니다. 변경 전 MCP가 7500 트윕 폭을 저장한 문제를 재현했습니다. 수정 후 Chrome 1280·390px와 MCP에서 7500 트윕 및 과도한 좌우 여백을 거절했습니다. 9600 트윕 저장본은 Writer 재저장 뒤에도 단·간격·본문이 일치했습니다. 거절 시 원본과 리비전이 그대로였고 성공 시 본문 XML의 용지 폭만 바뀌었습니다. |
| [기존 부동 그림을 인라인으로 전환 #92](https://github.com/qtaghdi/foloom/issues/92) | Writer가 저장한 위아래·사각 감싸기 그림을 Chrome과 MCP로 전환했습니다. 실행 취소·다시 실행, 그림의 크기·파일·대체 텍스트, 번호 캡션과 주변 본문을 비교했습니다. Writer PDF와 재저장 DOCX에서 인라인 그림과 캡션 위치를 확인했습니다. |
| [문단 스타일 탭 위치 #89](https://github.com/qtaghdi/foloom/issues/89) | Chrome 1440·390px에서 한 저장에 스타일 탭 위치 세 곳을 추가·해제하고, 상속 탭과 문단에 직접 지정한 탭의 위치를 비교했습니다. Chrome 재열기와 정확한 실행 취소, 오래된 리비전·중복 위치 거절, Writer 출력과 재저장을 확인했습니다. |

## XLSX 드롭다운의 시트 범위 이름

[데이터 유효성 #361](https://github.com/qtaghdi/foloom/issues/361)에서 Calc가
저장한 같은 이름의 시트 정의와 통합 문서 정의를 확인했습니다. Chrome·MCP에서
규칙이 있는 시트에 따라 다른 선택값을 읽고 위반을 거절했습니다. MCP에서
목록 원본과 대상 값을 같은 작업으로 수정하고 최종 목록을 적용했습니다.
세로 목록을 다른 이름의 가로 목록으로 교체하고 삭제·실행 취소를 검증했습니다.
규칙 교체 때 대상 시트의 XML만 바뀌고 다른 시트의 규칙과 이름 정의는
유지됐습니다. Calc 26.8.0.0.alpha0 재저장본에서 시트 이름이 붙은 참조와
별도 통합 문서 이름을 다시 확인했습니다. Excel의 직접 저장 검증은 남습니다.

## Calc 합계 피벗의 같은 값 새로 고침

[XLSX 피벗 #365](https://github.com/qtaghdi/foloom/issues/365)에서 Calc가
저장한 합계 피벗의 같은 숫자 두 개 중 하나를 변경했습니다. Chrome
1160·390px에서 보고서를 새로 고치고 다시 열어 51→52.5와 별도 개수 2를
확인했습니다. MCP에서는 두 행의 값을 다시 같게 만들고 음수를 추가해
52.5→54→22.75를 확인했습니다. 관계가 같은 캐시를 가리키면 거절하고,
실행 취소·다시 실행으로 파일을 복원했습니다. 바뀐 레코드, 보고서 숫자와
필요한 캐시 값 외의 OOXML 부분은 동일했습니다. Calc 재저장 뒤 Foloom에서
다시 집계해 25를 확인했습니다. 활성화된 Excel의 직접 새로 고침과 저장은 남습니다.

## Word 문서 재편집과 Calc 합계 피벗

| 이슈 | 재현 결과 |
| --- | --- |
| [표 셀 분리와 선택 #83](https://github.com/qtaghdi/foloom/issues/83) | Chrome 1440·390px 및 별도 탭에서 2×2 표의 셀 문단을 나누고 실행 취소·다시 실행했습니다. 역방향 선택과 이어 쓰기를 복원했습니다. Writer 재저장 뒤 표와 두 run의 굵게·기울임은 유지됐고 Writer가 새 문단 ID를 제거했습니다. |
| [문단 스타일 상속 #87](https://github.com/qtaghdi/foloom/issues/87) | 정렬과 읽기 방향 설정을 Chrome·MCP에서 상속으로 바꿨습니다. Writer 재저장 뒤 상속한 오른쪽 정렬과 굵게, 직접 설정한 다른 문단 위치가 유지됐습니다. Chrome에서 확인한 세로 쓰기 상속은 이 Writer 재저장본에서 제거됐습니다. |
| [단 사이 구분선 #90](https://github.com/qtaghdi/foloom/issues/90) | Writer의 같은 폭 2단 DOCX에서 Chrome 1440·1024·390px로 구분선을 끄고 저장했습니다. MCP는 오래된 요청을 거절했고 실행 취소로 바이트를 복원했습니다. Writer 26.8.3.1 재저장 뒤 두 단·간격 720 트윕은 유지됐고 PDF 중앙 구분선이 사라졌습니다. |
| [그림 번호 캡션의 재편집 #92](https://github.com/qtaghdi/foloom/issues/92) | Writer가 복합 SEQ로 다시 저장한 그림·번호 캡션을 Chrome과 MCP에서 본문 또는 같은 표 셀 안에서 이동했습니다. Writer PDF에서 번호 1이 유지됐고 기존 REF 링크가 옮긴 캡션으로 이동했습니다. |
| [대상 없는 필드 #95](https://github.com/qtaghdi/foloom/issues/95) | Chrome 1440·1024·390px에서 본문에 없는 두 북마크의 단순 REF와 복합 PAGEREF를 표시했습니다. 대상 이름과 저장된 값이 보존됐고 정상 참조는 키보드로 열렸습니다. Writer 재저장본에서도 MCP가 갱신을 거절하고 주변 문장의 저장과 정확한 실행 취소를 확인했습니다. |
| [Writer 텍스트 상자 반복 크기 편집 #97](https://github.com/qtaghdi/foloom/issues/97) | Writer 재저장본의 같은 텍스트 상자 두 표현을 Chrome과 MCP에서 250×60→280×84pt로 바꿨습니다. 다시 Writer로 저장한 뒤 270×72pt로 편집했습니다. 내용과 원본 관계가 유지됐으며 PDF가 뒤 문단의 위치 변화를 보여 주었습니다. |
| [Calc 합계 피벗 재계산 #365](https://github.com/qtaghdi/foloom/issues/365) | 같은 캐시 값의 두 행 중 하나가 바뀌거나 두 값이 하나로 합쳐지는 경우 Chrome·MCP로 새로 고쳤습니다. Calc 재저장과 다시 편집을 확인했습니다. 독립 개수 피벗은 2를 유지했습니다. |

## XLSX 숫자 규칙에 셀 주소 지정

[데이터 유효성 #361](https://github.com/qtaghdi/foloom/issues/361)에서
이전 MCP는 숫자 상한의 셀 주소를 거절했습니다. Chrome 1160px·390px에서
숫자 5와 같은 시트의 절대 주소 `$I$2`를 지정한 뒤 붙여넣기 13을 거절하고
12를 저장했습니다. 하한도 `$H$2`로 수정하고 규칙을 삭제한 뒤 실행 취소와
재열기로 확인했습니다. MCP는 같은 배치에서 바뀐 참조 셀의 최종값으로
대상 값을 검사했습니다. 거절 시 리비전과 파일이 유지됐고, 실행 취소
시 이전 파일의 바이트가 복원됐습니다. 공식 안정판 Calc 26.8.3.1의
재저장본에서 두 절대 주소, 입력값, 인접 드롭다운과 셀 서식이 유지됐습니다.
Excel의 직접 편집과 재저장은 남습니다.

## 문서 작성과 검토부터 슬라이드 삭제까지

| 이슈 | 재현 결과 |
| --- | --- |
| [빈 문서에서 복합 편집 #82](https://github.com/qtaghdi/foloom/issues/82) | Chrome에서 빈 DOCX에 실제 문단 5개와 약 4천 자 본문을 작성하고 저장·재열기했습니다. MCP로 표, 번호 4부터 시작하는 목록, PNG, 주석과 북마크 링크를 추가했습니다. Chrome 다운로드가 저장본과 동일한 것을 비교했고, Writer 26.8.3.1 재저장 후 각 구조와 텍스트를 확인했습니다. Word 직접 편집은 남습니다. |
| [점 북마크의 쪽 번호 #95](https://github.com/qtaghdi/foloom/issues/95) | Chrome 1440·390px에서 본문의 점 북마크가 쪽 번호 참조에 나타났고 텍스트 참조에는 나타나지 않았습니다. 저장·재열기와 키보드 이동, MCP 실행 취소·다시 실행과 원본 part 유지, Writer가 계산한 페이지 1을 확인했습니다. |
| [가져온 주석 위치 #96](https://github.com/qtaghdi/foloom/issues/96) | Writer가 만든 본문 점 주석과 표 셀 범위 주석을 Chrome 1440·390px에서 정확한 문단으로 이동했습니다. 앞에 문단을 추가하고 저장한 뒤 현재 위치로 연결됐고, 손상된 범위는 이유가 표시됐습니다. Writer 재저장과 MCP 재열기를 확인했습니다. |
| [PPTX 그림과 노트가 있는 장 삭제 #347](https://github.com/qtaghdi/foloom/issues/347) | Chrome 1280·1024·390px와 MCP로 Impress가 만든 3장 중 그림과 발표자 노트가 있는 가운데 장을 삭제했습니다. 삭제 대상 4개 part와 목록·유형 선언만 바뀌었습니다. Impress의 2장 출력과 재저장 뒤 양쪽 노트 및 공유 그림을 확인했습니다. |

## 원본 열 위치가 다른 Calc 피벗

[로컬 피벗 #365](https://github.com/qtaghdi/foloom/issues/365)에서 이전
패키지는 Calc가 저장한 여섯 열 합계·개수 보고서의 새로 고침을 거절했습니다.
Chrome 1160px·390px에서 둘째 열의 숫자와 여섯째 열의 텍스트를
붙여넣고 보고서를 각각 새로 고쳐 합계 51→53.5와 개수 1→2를 확인했습니다.
MCP는 각 보고서 시트, 그 캐시의 값 필드 및 해당 레코드만 갱신했고,
실행 취소·다시 실행으로 파일을 바이트 단위로 복원했습니다. 공식 안정판
Calc 26.8.3.1에서 세 사본을 다시 저장해 행·열·값의 배치와 독립
합계 14를 확인했습니다. Calc 재저장본을 Foloom으로 다시 열고 합계를
56.5로 새로 고쳤습니다. 활성화된 Excel에서의 직접 새로 고침·저장은 남습니다.

## Writer 구역 삽입과 콘텐츠 컨트롤 검증

| 이슈 | 재현 결과 |
| --- | --- |
| [다음 단 구역 삽입 #90](https://github.com/qtaghdi/foloom/issues/90) | Writer 26.8.3.1이 만든 1단·2단 문서의 첫 문단에 Chrome·MCP로 구역을 삽입했습니다. 본문과 기존 용지·단 설정을 유지하고 `nextColumn`을 저장합니다. Writer PDF에서 1단 문서가 Chrome과 같은 위치에서 쪽을 넘겼습니다. Writer 재저장 시 구역 유형을 정규화했습니다. |
| [인접 표 셀의 그림과 캡션 #92](https://github.com/qtaghdi/foloom/issues/92) | Chrome 1280·1024·390px와 MCP에서 Writer 문서의 그림과 복합 SEQ 캡션을 같은 행의 빈 같은 폭 셀로 함께 옮겼습니다. 다른 10개 part는 일치했습니다. Writer 재저장 뒤 PDF에서 캡션과 REF 목적지가 120pt 이동했고 원래 링크 영역은 유지됐습니다. Foloom에 남아 있는 복합 필드 경계 표시는 [#95](https://github.com/qtaghdi/foloom/issues/95)에서 추적합니다. |
| [콘텐츠 컨트롤 ID 확인 #301](https://github.com/qtaghdi/foloom/issues/301) | Writer가 만든 문서의 머리글과 본문에 같은 ID를 가진 합성 충돌을 넣었습니다. Chrome 1440·390px와 MCP에서 충돌한 날짜의 쓰기를 막고 정상 날짜·드롭다운·확인란의 저장·재열기와 정확한 실행 취소를 확인했습니다. Writer 재저장 뒤 정상 ID와 값이 유지됐습니다. Writer는 가져온 중복을 수정하지 않고 머리글 변형에 복제했습니다. Word의 실제 저장은 남습니다. |

## 문단 스타일과 가져온 목록·그림 번호

| 이슈 | 재현 결과 |
| --- | --- |
| [다음 문단 스타일 #87](https://github.com/qtaghdi/foloom/issues/87) | 직접 서식과 글자 스타일이 있는 제목 끝에서 Enter를 눌러 다음 14pt 가운데 본문 스타일을 적용했습니다. Chrome 1440·390px와 MCP에서 저장·실행 취소와 원래 문자권별 서식 보존을 확인했습니다. Writer 재저장본에서 제목과 새 본문, `w:next`가 유지됐습니다. |
| [목록 들여쓰기 표시 #89](https://github.com/qtaghdi/foloom/issues/89) | Writer가 작성한 목록의 36pt·내어쓰기 18pt를 Chrome 1440·390px 문단 서식에 표시했습니다. 첫 항목만 54pt로 저장했고 둘째 항목과 번호 정의는 유지됐습니다. Writer PDF에서 첫 항목 문구만 18pt 움직였습니다. |
| [Writer 분할 SEQ 그림 번호 #95](https://github.com/qtaghdi/foloom/issues/95) | Chrome 1280·1024·390px에서 본문과 표의 그림 번호와 설명을 표시했습니다. 지원 REF에서 캡션으로 이동하고, 잠긴 필드는 기존 보호 표시를 유지합니다. MCP는 저장된 번호의 직접 변경을 거절했고 Writer 재저장 뒤 OOXML 필드 및 PDF 링크 위치가 유지됐습니다. |
| [Writer 북마크 REF·PAGEREF #95](https://github.com/qtaghdi/foloom/issues/95) | Chrome에서 필드 결과와 링크만 표시하고 주변 일반 텍스트는 저장할 수 있습니다. 미계산 쪽 번호와 없는 북마크의 안내, 잠긴·손상된 필드의 보호 표시를 확인했습니다. MCP의 참조 갱신과 북마크 이름 변경·삭제·실행 취소 및 Writer 재저장 뒤 PDF 링크 위치를 검증했습니다. |

## Calc 피벗의 페이지 필터

[로컬 피벗 #365](https://github.com/qtaghdi/foloom/issues/365)에서 기존
패키지는 전체 및 한 항목을 선택한 Calc 보고서의 새로 고침을 거절했습니다.
Calc 26.8.3.1은 단일 항목 인덱스를 담은 합성 파일을 열고 필터 결과를
집계한 뒤 제외한 항목을 네이티브 캐시에 표시했습니다. Chrome 1160px·390px와
MCP로 Active에 속한 값을 바꿔 22→26.5를 확인했습니다. 다른 항목에 속한
행의 값은 해당 캐시만 바뀌었습니다. MCP는 전체 페이지 60→64.5와 이전
리비전 거절, 바이트 단위 실행 취소·다시 실행을 확인했습니다. Chrome·MCP의
사본을 Calc에서 다시 저장하고 페이지 선택, 집계값과 독립 합계 25를
대조했습니다. 자동 회귀에서는 전체 페이지 개수 1→2를 확인했습니다.
이 검증은 전체와 한 항목 선택을 다뤘으며 여러 항목은 후속 검증에서 다뤘습니다.

## Calc가 다른 셀 문자열을 같은 값으로 저장하는 경우

[#440](https://github.com/qtaghdi/foloom/issues/440)의 합성 CSV를 Calc
26.8.3.1에서 직접 읽었습니다. Calc가 만든 ODS에는 `_x005F_x0041_`과
`_x0041_`이 각각 남았습니다. 동일 ODS를 Excel 2007 및 Excel 2010+
XLSX 필터로 변환하면 두 셀이 같은 공유 문자열 `_x005F_x0041_`을
가리켰고, Calc 재열기에서 두 값이 모두 `_x0041_`로 표시됐습니다.
양쪽 대조 셀은 유지됐습니다. 이 실험은 Foloom이나 기존 XLSX를 거치지
않습니다. Calc의 일반 문자열 내보내기는 이 표기를 이미 이스케이프한
문자열로 판단해 그대로 씁니다. [LibreOffice 26.8.3.1 직렬화 코드](https://github.com/LibreOffice/core/blob/861effc5289d539f15c4c18d1ba8579ffd78728b/sax/source/tools/fastserializer.cxx#L225-L242)
· [XLSX 내보내기 호출](https://github.com/LibreOffice/core/blob/861effc5289d539f15c4c18d1ba8579ffd78728b/sc/source/filter/excel/xestring.cxx#L386-L394)

## 원격 문단 편집과 기존 목록 이어쓰기

| 이슈 | 재현 결과 |
| --- | --- |
| [다른 탭·MCP의 문단 편집 #83](https://github.com/qtaghdi/foloom/issues/83) | 독립 Chrome 세션과 MCP에서 일반 본문 1440px와 같은 표 셀 390px의 원격 분리·병합을 확인했습니다. 선택 양끝과 방향, AI 활동의 결과 문단 위치가 유지됐습니다. 미저장 구조 초안은 충돌 뒤에도 유지됐고 이력으로 원본 바이트를 복원했습니다. Writer 재저장은 혼합 서식을 유지하고 `w14:paraId`를 제거했습니다. |
| [기존 하위 번호 이어쓰기 #89](https://github.com/qtaghdi/foloom/issues/89) | Chrome 1440·390px에서 Writer 문서의 기존 목록과 하위 수준을 골라 1.2.를 저장했습니다. 다른 영문 목록과 번호 XML이 유지됐으며 MCP의 같은 문단 변경 계약과 바이트 단위 실행 취소를 확인했습니다. Writer 26.8.3.1 재저장 뒤 PDF에서도 1.2.와 독립 A) 목록을 확인했습니다. |

## XLSX 숫자 제한의 셀 타입

[데이터 유효성 #361](https://github.com/qtaghdi/foloom/issues/361)에서
이전 MCP는 5~10 정수 범위에 들어가는 문자열을 저장했습니다.
Calc 다시 열기에서 해당 셀은 텍스트로 구분됐습니다. 수정 후 Chrome
1160px·390px에서 직접 입력한 7과 붙여넣은 8은 숫자로 저장됐고, 앞에
작은따옴표를 붙인 입력은 거절됐습니다. MCP는 숫자 모양 문자열의 단일
입력과 여러 셀 붙여넣기를 거절하고 파일 및 리비전을 유지했습니다.
Calc 26.8.3.1 재저장에서도 숫자 제한과 범위 밖의 텍스트 타입을 보존했습니다.
이 때 가져온 날짜 중지 규칙의 범위 밖 입력은 저장 경계를 통과했고,
후속 날짜 검증에서 수정했습니다.

## XLSX 날짜 중지 규칙과 날짜 체계

[데이터 유효성 #361](https://github.com/qtaghdi/foloom/issues/361)에서
이전 Chrome은 1904 통합 문서에 1900 일련번호를 저장해 2024년 2월 29일을
2028년 3월 1일로 바꿨습니다. Chrome 1160px·390px에서 다시 윤일을
입력하고 3월 1일을 붙여넣어 각 체계의 숫자와 날짜를 확인했습니다.
2월 30일과 범위 밖 12월 31일은 거절됐습니다. MCP는 정수·소수
일련번호를 저장했으며 날짜 문자열과 수식, 일부만 올바른 붙여넣기를
파일과 리비전을 유지한 채 거절했습니다. Calc 26.8.3.1에서 각 사본을
다시 저장한 뒤 날짜 체계, 날짜 중지 규칙과 옆 드롭다운을 대조했습니다.
활성화된 Excel의 직접 저장 검증은 남습니다.

## 여러 항목을 선택한 Calc 피벗

[로컬 피벗 #365](https://github.com/qtaghdi/foloom/issues/365)의 기존
패키지는 Calc 26.8.3.1이 저장한 세 항목 중 두 항목 선택을 거절했습니다.
Chrome 1160px·390px 및 MCP에서 선택된 Active와 Paused의 값을 각각
수정해 합계 56→60.5→62.5를 확인했습니다. 제외된 Archived의 값을
수정하면 해당 값 캐시만 바뀌었습니다. 원본 필터를 수정해 캐시와 불일치하는
경우는 거절됐으며 실행 취소·다시 실행은 파일을 바이트 단위로 복원했습니다.
MCP에서 같은 필터를 가진 개수 피벗의 빈 값을 채워 3→4도 확인했습니다.
Calc 재저장 뒤 네 파일 모두 필터 멤버, 보고서와 독립 집계를 유지했습니다.
복수 행·열 필드 및 활성화된 Excel의 직접 새로 고침·저장은 남습니다.

## XLSX 날짜 제한의 같은 시트 참조

[데이터 유효성 #361](https://github.com/qtaghdi/foloom/issues/361)에서
Calc 26.8.3.1은 1900·1904 파일 모두 날짜 중지 규칙에 두 절대 주소
`$H$2`와 `$I$2`를 저장했습니다. 이전 패키지는 하한보다 이른 날짜도
저장했습니다. Chrome 1160px·390px에서 3월 1일을 저장한 뒤 상한을
2월 29일로 당겼습니다. 같은 3월 1일은 거절됐고 2월 28일은 다시
열었을 때 유지됐습니다. MCP는 원본과 입력을 함께 바꿀 때 최종 상한으로
검사했고, 수식·텍스트·빈 원본과 역순 비교값은 파일 및 리비전을
유지한 채 거절했습니다. Calc 재저장 뒤 날짜 체계, 참조 주소와 인접
드롭다운을 대조했습니다. Excel 직접 저장 검증은 남습니다.

## 남은 기능과 환경

| 영역 | 후속 조건 |
| --- | --- |
| Word 입력과 편집 | 문단·선택·이력·서식·목록·페이지·그림의 보호 및 조판 경계 #82 #83 #85 #87 #89 #90 #92 |
| Word 확장 형식 | 복합 참조·검토·고급 개체 #95 #96 #97, 고급 부동 배치, SmartArt #299, 콘텐츠 컨트롤 #301, Writer 차트의 원본 주소가 없는 경우 읽기 전용 유지 |
| Excel | 규칙의 Excel 보존 #361, 외부·이전 피벗 호환과 Excel 확인 #365 |
| Microsoft 앱 | 활성화된 Word·Excel·PowerPoint의 직접 편집·별도 저장·재열기 #304 #343 #347. Word 서버 이력 재검증 #86은 #304에서 계속 추적 |
| 입력 환경 | OS 일본어·중국어 IME와 모바일 실기기의 선택·저장·재열기 #305 |

외부 앱은 제목, 값 또는 원본의 해시만 확인하는 경로와 실제로 수정·재저장하는
경로를 각각 기록합니다. PDF의 글꼴과 배치는 설치된 글꼴과 렌더러에 따라
문서별로 확인합니다.

[열린 이슈](https://github.com/qtaghdi/foloom/issues?q=is%3Aissue+is%3Aopen)에서
수용 조건과 최신 상태를 확인합니다.
