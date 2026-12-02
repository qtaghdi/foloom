# 형식별 지원표

기준: 2026-11-03. DOCX는 비공개 실험 범위입니다.
이 문서는 현재 기능과 초기 제공 범위이며 모든 문서의 완전 호환 선언이 아닙니다.
공통 요구사항은 [제품 명세](product-spec.md)를 따릅니다.

## 상태와 증거 규칙

- 일부 구현: 제한된 기능이 있으며 남은 한계가 있음
- 계획: 제품 범위로 선택했지만 구현 없음
- 연구: 가능성과 범위가 아직 결정되지 않음
- 연기: 초기 제공 범위에서 의도적으로 제외

지원으로 올리려면 작업 이름, 실제 진입점, 대표 fixture, 재현 가능한 결과가
필요합니다. 라이브러리 기능만으로 제품 지원이 되지 않습니다. AI 도구와 사람
editor의 진입점도 따로 기록합니다.

## 현재 제품 지원

작업 공간에서 XLSX, DOCX와 PPTX를 열어 각 형식이 지원하는 범위를 편집합니다.

| 형식 | 열기와 검사 | 새로 만들기 | 렌더링 | 편집 및 native 저장 | 관련 없는 내용 보존 | 변환 및 export |
| --- | --- | --- | --- | --- | --- | --- |
| XLSX | 시트, 수식, 범위, 지원 개체와 규칙 | 기본 시트가 있는 빈 통합 문서 | 격자와 기본 조건부 서식 | 셀·수식·서식·시트 관리, 지원 유효성과 규칙 | 호환성 corpus 및 기본 규칙 | Calc 인쇄 PDF |
| DOCX | 일부 구현 | 기본 문단·표 | 본문과 페이지 미리보기 | 본문·표·기본 서식·지원 개체 편집 | 호환성 corpus 범위 일부 구현 | Writer 조판 PDF 및 브라우저 인쇄 |
| PPTX | 슬라이드·텍스트·지원 노트 | 한 장의 기본 프레젠테이션 | 기본 텍스트·도형·이미지 미리보기와 별도 관객 창 | 기본 개체 작성·배치, 지원 네이티브 자리 표시자와 레이아웃, 마스터 배경·제목 글꼴·공통 문구, 슬라이드 순서와 지원 노트 | 관련 없는 XML과 패키지 부분 유지 | Impress 정적 PDF |
| PPT | 로컬 LibreOffice 가져오기 | 계획 | 변환한 PPTX에서 지원 | 변환한 PPTX로 저장 | 원본 PPT 보존 | PPTX로 새 출력 |
| HWPX | 계획 | 계획 | 계획 | 계획 | 계획 | 연구 |
| binary HWP | 연구 | 연기 | 연구 | 연구 | 연구 | 연구 |
| PDF | 계획 | export pipeline으로 계획 | 계획 | 제한 작업 계획 | 계획 | 연구 |

PDF는 Writer로 저장된 DOCX를 조판하고, Calc로 XLSX 인쇄 레이아웃을 출력하며, Impress로 PPTX 슬라이드를 별도 파일로 출력합니다. DOC, XLS, 매크로 형식,
ODF, CSV를 직접 편집하는 기능은 별도 제품 범위입니다.

## 형식별 첫 범위

| 형식 | 첫 유용한 제공 | 보존하거나 경고할 내용 | 연기 또는 미결정 |
| --- | --- | --- | --- |
| XLSX | 빈 통합 문서 생성, 기존 통합 문서의 셀, 수식, 기본 서식, 범위, 시트 크기, 기존 drawing | 손대지 않은 수식, 서식, validation, conditional formatting, chart, image, link, name, comment | 이미지 삽입, 고급 차트, 전체 수식 계산, macro, 암호화 |
| DOCX | 단순 문서 생성, paragraph/run/table 검사와 편집, native 저장 | section, header/footer, comment, note, media, relationship, unknown part | 정확한 페이지 나눔, 복잡한 필드와 부동 배치, 구조·추적 변경의 확대 |
| PPTX | 기본 덱 생성, 텍스트·도형·이미지 편집, 레이아웃 선택, 기존 노트와 발표 | theme, master, note, relationship, 미지원 animation metadata | animation 작성, embedded application object, 전체 재생 fidelity |
| HWPX | 기본 문서 생성, section, text, 단순 table, native 저장 | paragraph 및 문자 속성, control, media, untouched package | 복잡한 layout과 control, engine, proprietary extension |
| binary HWP | 복사본에서 검사 또는 변환 가능성 prototype | 평가 중 원본 binary 무변경 | native 편집, 생성, round-trip 보장 |
| PDF | page 렌더링, text 검사, annotation, 지원 form, page 구성 | 검증 범위의 page content, annotation relationship, form value | 임의 text reflow, OCR, 보안 redaction, signature, engine |

보존 항목은 무조건 약속이 아니라 검증 의무입니다. 보존할 수 없으면 제한을 알리고
안전하지 않은 native overwrite를 거부합니다. 시각 overlay를 underlying content의
보안 삭제로 표현하면 안 됩니다.

## XLSX 상세 기준

일반 셀 입력과 범위 붙여넣기는 SpreadsheetML 제어 표기와 같은 모양의
텍스트를 원문 그대로 저장합니다. 예를 들어 새로 입력한 `_x0041_`은 해당
문자열로 다시 열리고, 기존 파일이 문자 `B`를 `_x0042_`로 인코딩했다면
`B`로 읽습니다. Calc 26.8 alpha와 안정판 26.8.3.1은 두 표기가 밑줄을 공유하는
`_x005F_x0041_`을 열 때 원문을 표시하지만, XLSX로 다시 저장한 사본에서는
`_x0041_`로 표시합니다. [네이티브 검증 기록](office-native-qa.md)

| 기능 | 현재 동작 | 남은 증거 또는 작업 |
| --- | --- | --- |
| 새 통합 문서 | 작업 공간에서 기본 시트가 있는 작업 복사본 생성 및 다운로드, MCP `create_workbook`으로 새 절대 경로 생성 | 템플릿 생성 |
| 워크시트 관리 | 탭에서 추가·이름 변경·삭제, MCP에서 `add_sheet`, `rename_sheet`, `delete_sheet` 각각 한 건씩 요청 | 자동 참조 갱신, 시트 이동·복사 |
| 셀, 수식, 범위, 기본 서식 | 사람 및 AI 작업 저장, cached value와 browser preview 구분, native 재계산 요청 | Excel fixture와 native 재계산 증거 |
| 행과 열 삽입 및 삭제 | 사람 editor와 AI 작업 경로 | 구조 편집 fixture 확대 |
| 이미지 | 기존 이미지 표시·이동·크기·삭제와 로컬 드로잉에 PNG·JPEG 추가 | 공유 관계와 Excel 직접 검증 |
| 차트 | 세로 막대·꺾은선·원형 작성, 단순 계열의 범주·숫자 참조 수정, 미리보기·이동·크기·삭제 | 복합 차트와 축, 범례, 스타일 및 Excel 직접 검증 |
| 데이터 유효성 | 리터럴 목록, 같은 시트의 단일 행이나 열과 지원 시트·통합 문서 범위 이름, 숫자 또는 같은 시트 절대 셀을 비교하는 정수·소수 규칙 작성·수정·삭제와 실행 취소, 중단형 규칙의 쓰기 검증 | 외부·수식 기반 목록 작성, Excel 직접 검증 |
| 조건부 서식 | 숫자 또는 같은 시트의 절대 셀을 비교하는 단색 채우기 규칙 작성·수정·삭제·실행 취소, 기존 일반 규칙 표시 | 고급 규칙 작성, Excel 직접 검증 |
| undo와 redo | 서버 소유, 리비전 기반, 제한된 영속 이력 | 무제한 이력이나 audit system이 아님 |
| 보존 | 생성 및 LibreOffice fixture에서 관련 없는 편집과 reopen | Microsoft Excel fixture와 더 넓은 corpus |
| 데스크톱 호스트 | MCP 전송, browser-first editor, 선택적 app resource | 호스트별 모드 인증 |

보호된 워크시트에서는 셀 자체에 잠금 해제가 명시된 병합되지 않은 칸의
값과 수식만 변경할 수 있습니다. 붙여넣는 범위에 잠긴 칸이 포함되면 작업
전체를 거부합니다. 행·열, 서식, 병합, 시트 구조와 보호 범위의 변경 및
행·열 서식에서만 잠금이 해제된 칸은 보호가 있는 경우 지원하지 않습니다.

워크시트 이름은 중복될 수 없으며 최소 한 시트가 표시되어야 합니다. 다른 시트의
수식, 이름, 링크 등에서 참조할 가능성이 확인되거나 참조를 검사할 수 없는
통합 문서에서는 이름 변경·삭제를 중단합니다. 구조화된 표가 있는 시트의 삭제도
제한합니다. 각 저장이 이력 한 단계이고 오류가 나면 원본과 리비전을 유지합니다.

증거는 [XLSX corpus](../testdata/xlsx/compatibility/README.md),
[corpus tests](../internal/formats/xlsx/compatibility_test.go),
[작업 계약](../internal/formats/xlsx/types.go),
[전송 테스트](../internal/transport/httpapi/server_test.go),
[호스트 인증](host-compatibility.md)을 참고하세요.

### XLSX 차트 작성과 데이터 범위 편집

**차트** 메뉴에서 같은 시트의 범주·숫자 범위를 선택해 세로 막대,
꺾은선 또는 원형 차트를 추가합니다. 기존 단순 차트는 계열을 선택해
범주와 숫자의 참조를 바꿀 수 있습니다. 원본 셀은 그대로 두고 선택한
계열의 참조와 차트 캐시를 갱신합니다. 편집은 서버 실행 취소 이력에
포함됩니다. 여러 계열의 새 차트는 MCP에서 작성할 수 있습니다.

MCP `apply_operations`의 단독 `add_chart` 작업에 `sheet`, 기준 `cell`,
`chart.kind` (`col`, `line`, `pie`) 및 `chart.series`를 지정합니다.
각 계열은 `categoryRange`와 `valueRange`, 선택적으로 `nameCell`을
받습니다. `set_chart_series`는 시트, 기존 차트의 기준 셀, `objectId`,
1부터 시작하는 `chartSeriesIndex`와 새 범위를 사용합니다. 원형은 한
계열을 지원합니다. 모든 범위는 같은 시트에서 길이가 일치하는 최대
200개의 행 또는 열 셀로 지정합니다.

이미 연결된 그림과 다른 차트는 그대로 유지됩니다. 외부·공유 관계,
혼합 차트, 다단계 범주, 계산 결과가 저장되지 않은 수식 및 숫자가
아닌 값 범위는 지원되는 편집 범위에서 제외합니다.

### XLSX 그림 삽입

**그림 삽입**에서 시트·기준 셀과 로컬 PNG 또는 JPEG를 선택합니다.
512 KiB 및 2048 × 2048px 이하를 받아 원래 비율로 제한된 초기 크기에 저장합니다.
기존 로컬 드로잉이 있으면 이전 그림과 차트를 유지하며 기준 셀에 새 그림을 추가합니다.
이미 그림이 있는 기준 셀과 공유·외부 드로잉에는 추가할 수 없습니다. 다른 시트의
드로잉 부분은 변경하지 않습니다.
MCP `apply_operations`의 독립 `add_image` 작업은 `sheet`, `cell`,
데이터 URI 접두사 없는 `imageBase64`를 사용합니다.

### XLSX 데이터 유효성

**셀 범위 또는 기존 이름 참조**에서 같은 시트의 원본 범위나
통합 문서에 이미 정의된 이름을 입력합니다. 원본은 대상과 겹치지 않는 단일
행 또는 열의 최대 100개 셀입니다. 선택값은 행에서 왼쪽부터, 열에서 위부터
읽습니다. 파일에는 절대 주소를 저장합니다. 한 저장 요청에서 원본과
대상 셀을 함께 수정할 때 새로 확정될 목록을 기준으로 검증합니다.
다른 편집에서 원본 값이 바뀌면 브라우저의 가로 목록도 갱신됩니다.
직접 저장한 텍스트·숫자·논리값을 지원합니다.

규칙이 있는 시트의 범위 이름과 통합 문서 전체에 적용되는 범위 이름에 같은
원본 제한을 적용합니다. 두 범위에 같은 이름이 있으면 규칙이 있는 시트의
정의가 우선합니다. Calc가 같은 시트 이름을 붙여 다시 저장한 기존 규칙도
읽습니다. 한 범위에 중복으로 정의된 이름, 다른 시트 범위 이름을 직접
가리키는 식, 수식과 외부 주소가 있는 정의와 규칙은 보존합니다.

MCP의 `set_data_validation`에서 `validation: {type: "list", sourceRange: "H2:H4"}`
또는 `validation: {type: "list", sourceName: "ValidTeams"}`를 사용합니다.
`read_range`에서 지원하는 이름과 실제 원본의 시트·주소·선택값을 확인할 수 있습니다.

편집기의 **데이터 유효성**에서 시트와 단일 직사각형 범위를 선택합니다.
**현재 규칙 불러오기**로 리터럴 규칙의 값을 확인하고 저장하거나 삭제할 수
있습니다. 범위의 기존 규칙 전체가 정확히 일치해야 수정하거나 삭제합니다.
겹친 범위, 확장 규칙, 사용자 정의 수식 및 지원 범위 밖의 참조 규칙은 보존합니다.

MCP `apply_operations`의 `set_data_validation`은 `sheet`, `range` 및
`validation`을 받습니다. 목록은 `type: "list"`와 `options`를 사용합니다.
정수와 소수는 `type: "whole"` 또는 `"decimal"` 및 `operator`를
사용합니다. 첫 비교값은 숫자 `minimum`이나 같은 시트의 절대 주소
`minimumCell`로 지정합니다. 둘째 비교값도 필요한 조건에서는 숫자
`maximum` 또는 주소 `maximumCell`을 지정합니다. 한 규칙에서 숫자와
주소를 섞어 사용할 수 있습니다. 주소는 대상과 겹치지 않고 저장된 유한
숫자를 가져야 합니다. 브라우저의 비교값 입력란에도 `$H$2`처럼 입력합니다.
`delete_data_validation`은 같은 범위의 규칙을 삭제합니다. 규칙 변경은
독립 요청에서 저장하며 기존 리비전과 실행 취소를 사용합니다. 적용할 범위는
최대 10,000개 셀입니다.

지원하는 중단형 규칙은 브라우저와 MCP가 공유하는 저장 경계에서 입력 및
붙여넣기를 확인합니다. 결과를 검증할 수 없는 수식 입력은 해당 범위에서
거부합니다. 기존 셀 값은 규칙 변경만으로 수정하지 않습니다. Calc가 재저장
때 덧붙이는 사용하지 않는 두 번째 값은 리터럴 목록과 단일 값 숫자 비교에서
제외하고 원래 조건을 적용합니다. 목록의 작은따옴표와 앰퍼샌드가 포함된
텍스트는 원본 XML에 저장된 문자열로 검사합니다. 두 값을 쓰는 범위 비교에서는 0도 실제
경계값으로 검사합니다. 가져온 정수·소수 중단형 규칙의 같은 시트 절대 셀
비교값은 저장된 유한 숫자로 읽습니다. 원본과 입력값을 한 작업에서 바꾸면
최종값을 사용합니다. 빈 값·텍스트·수식·겹치는 원본을 숫자 비교값으로
사용하는 대상 쓰기는 거절하고 원래 규칙을 보존합니다.
저장본과 리비전이 같은 단일 입력 거절은 셀에서 이유를 알려 주고 확정값을
복원합니다. 이어서 올바른 값을 입력해 저장할 수 있습니다. 외부 수정·다른
리비전과 충돌하거나 저장 결과를 확인할 수 없으면 복구 흐름을 사용합니다.

### XLSX 조건부 서식

숫자 비교의 각 값에는 같은 시트의 절대 셀 주소를 사용할 수 있습니다.
예를 들어 `$H$2`를 입력하면 XLSX가 그 셀을 비교값으로 참조합니다. 브라우저는
숫자 값의 비교 결과를 미리 보며, 문서에는 셀 참조를 그대로 저장합니다.
MCP에서는 숫자 `minimum`, `maximum` 대신 해당 값의 `minimumCell`,
`maximumCell`에 주소를 전달합니다.

편집기의 **조건부 서식**에서 단일 직사각형 범위, 숫자 비교 조건과 단색
채우기를 지정합니다. **현재 규칙 불러오기**에서 같은 범위의 지원 규칙을
우선순위로 선택할 수 있습니다. 비어 있는 우선순위를 지정하거나 공란으로
두어 기존 순서를 유지합니다. 새 규칙을 공란으로 저장하면 마지막에
추가합니다. 점유된 우선순위는 기존 규칙을 밀어내지 않고 거부합니다.

MCP `apply_operations`의 `set_conditional_format`은 `sheet`, `range`와
`conditional`의 `operator`, `minimum`, `fill`을 받습니다. 범위 비교에는
`maximum`도 사용합니다. `conditional.priority`는 새 우선순위입니다.
기존 규칙을 변경하거나 `delete_conditional_format`으로 삭제할 때는 현재
`rulePriority`를 지정합니다. `read_range`의 `conditionalRules`에서 편집할
수 있는 규칙을 찾을 수 있습니다. 변경은 독립 요청으로 저장되며 실행을
취소할 수 있습니다.

다중 범위, 수식, 복합 서식, 중단 조건 및 확장 규칙은 읽기 전용입니다.
기존 XML 규칙과 차등 서식의 번호를 보존하고, 선택한 워크시트와 새 색이
필요한 경우의 스타일 파트만 변경합니다.

### XLSX 표

브라우저의 **표 만들기**에서 저장된 텍스트 머리글을 가진 범위를 선택하고
표 이름과 필터 단추 포함 여부를 지정합니다. 새 표와 스타일은 XLSX에
저장되며 실행 취소할 수 있습니다. 다음 열기에서 표 이름과 범위를
`read_range`의 `tables`로 찾을 수 있습니다.

MCP `apply_operations`의 `create_table`은 `sheet`, `range`, `tableName`과
선택적인 `tableAutoFilter`를 받습니다. 범위에는 서로 다른 텍스트 머리글과
최소 한 데이터 행이 필요합니다. 기존 표, 시트 필터·정렬 범위, 병합 및
배열 수식과 겹치는 범위를 거부합니다.

**표 필터**에서 범위의 표를 찾고 저장된 텍스트 열의 값을 선택합니다.
선택한 값과 일치하는 행이 보이며 필터를 지우거나 실행 취소할 수 있습니다.
같은 화면에서 한 열의 일반 텍스트나 숫자를 기준으로 표를 정렬할 수 있습니다.
행에 있는 셀 서식은 함께 이동하고 표 밖 셀은 유지됩니다. 범위 변경은
현재 머리글과 열을 유지하면서 끝 행을 바꿉니다. 열린 텍스트 필터는 먼저
해제합니다. 정렬을 할 때 수식·이름이 있는 통합 문서와 숨김·병합 등을
포함하는 범위는 원본과 리비전을 보존하며 거절합니다.

MCP의 `sort_table`은 `sheet`, `tableName`, `tableSort: {column, descending}`을
받습니다. `resize_table`은 `sheet`, `tableName`, 새 `range`를 받습니다.

MCP의 `set_table_filter`는 `sheet`, `tableName`과
`tableFilter: {column, values}`를 받습니다. 열 번호는 표 안에서 1부터
시작합니다. `clear_table_filter`는 이름을 지정하고 필터 단추를 유지합니다.
숫자·빈 셀·수식 열, 고급 필터, 다른 표와 공유하는 행 및 임의로 숨긴 행의
필터 수정은 제한합니다. 기존 표의 범위 변경과 정렬은 후속 범위입니다.

### XLSX 외부 데이터

시트에 저장된 값은 읽을 수 있습니다. 데이터 연결, 쿼리 테이블, Power Query의
DataMashup, 데이터 모델을 포함한 통합 문서는 읽기 전용으로 엽니다. 브라우저
호환성 안내와 MCP 통합 문서 스냅샷에서 표시하며, 편집·이력 복원을 거부하고
그대로 다운로드할 수 있습니다. Foloom은 외부 쿼리를 실행하거나 연결을 새로
고치지 않습니다. 다른 통합 문서를 참조하는 기존 외부 수식 링크는 별도입니다.

확인한 합성 표본은 표준 경로의 연결·쿼리 테이블, 이름공간으로 식별한 Custom XML
Power Query, 콘텐츠 타입으로 선언한 데이터 모델입니다. 쓰기 거부 시 스냅샷
리비전·이력과 전체 파일 바이트를 비교합니다. 데이터 공급자와 Excel 고급 기능의
실행 호환성은 이 검사 범위 밖입니다.
[Power Query Custom XML 명세](https://learn.microsoft.com/en-us/openspecs/office_file_formats/ms-qdeff/41c5ab1e-6fcc-4355-9543-3125b01bed19)와
[Excel 데이터 모델 part 명세](https://learn.microsoft.com/en-us/openspecs/office_standards/ms-xlsx/2e8ec4ac-000c-46e0-a1a7-8f7cb5b4e862)를 참고했습니다.

### XLSX 로컬 피벗

**피벗 만들기**에서 저장된 원본 범위의 머리글을 불러옵니다. 행·열·값과
선택 필터를 정하고 비어 있는 별도 워크시트에 합계 또는 개수 보고서를
작성합니다. 새 파일에는 현재 표시값과 표준 XLSX 피벗·캐시 정의가 함께
저장됩니다. 개수는 저장된 텍스트, 숫자, 논리값을 셉니다. 빈 셀은 제외하며
해당 행이나 열의 그룹은 보고서에 유지됩니다. 합계는 저장된 숫자를 사용합니다.
**피벗 원본**에서 불러온 범위와 겹치는 이름 있는 표를
선택할 수 있습니다. 표는 머리글이 있는 로컬 데이터로 제한됩니다.
**피벗 새로 고침**은 고정 원본 범위 또는 원본 표의 현재 범위를 다시
집계합니다. 표의 끝 행만 늘리거나 줄여도 보고서에 반영됩니다.
여러 보고서는 각각 비어 있는 별도 워크시트에 만들 수 있습니다. Foloom이 기록한 보고서·네이티브 정의와
캐시의 상태를 확인한 뒤 결과 표와 배치 범위를 갱신합니다.
**피벗 필드 변경**에서는 현재 행·열·값·필터와 집계 방식이 표시됩니다.
새 값을 고르면 같은 원본 범위와 캐시에서 새 네이티브 배치와 결과를 만듭니다.
출력 보고서나 헤더를 편집했거나, 예전 버전·다른 앱이 작성 또는 재저장한
정의를 확인할 수 없으면 현재 파일을 보존하고 호환 스프레드시트 앱에서
새로 고침할 수 있습니다.

MCP의 독립 `create_pivot` 작업은 원본 `sheet`, `range` 또는
`tableName` 중 하나, 그리고
`pivot: {outputSheet, rows, columns, values, filter, aggregate}`를 사용합니다.
각 필드 번호는 원본 범위 안에서 1부터 시작합니다. `filter`는 생략할 수 있고
`aggregate`는 `sum` 또는 `count`입니다. 독립 `refresh_pivot` 작업의
`sheet`에는 보고서가 있는 워크시트 이름을 지정합니다. Foloom에서 만든
보고서의 시트를 MCP `read_pivot`으로 읽으면 현재 필드, 원본 범위, 표 이름(있는 경우),
리비전을 반환합니다. 편집할 보고서의 네이티브 부분과 캐시가 다른
피벗과 공유되지 않는지 확인합니다.
Calc 26.8 alpha는 늘어난 원본 표에서 네이티브 피벗을 다시 계산했습니다.
Calc는 파일을 다시 저장할 때 표 이름 참조를 고정 셀 범위로 바꿉니다.
Foloom은 Calc에서 재저장한 일부 고정 범위 합계 피벗의 숫자를 다시 집계합니다.
수식이 없는 통합 문서에서 행과 열 각각 한 필드, 숫자 값 한 필드, 필터 없는
단일 보고서와 독립 캐시를 사용하며 그룹과 배치가 유지되어야 합니다.
같은 캐시 값을 쓰던 원본 행 중 일부만 바뀌거나 여러 값이 같아지면
값 전용 필드의 해당 레코드만 다시 연결합니다. 현재 참조하는 값은 기존
인덱스를 사용하고, 새 값에는 비어 있는 인덱스를 먼저 재사용합니다.
Calc가 저장한 고정 주소를 기준으로 집계하며 결과 셀, 값 캐시와 선택한
레코드의 필요한 값만 바꿉니다.
같은 배치의 개수 피벗은 캐시에 이미 있는 숫자·텍스트나 빈 값으로 원본을
바꾼 경우 새로 고칠 수 있습니다. 숫자 `0`과 텍스트 `"0"`은 별도 항목을
사용합니다. 고정 범위와 그룹이 동일해야 합니다. 값 필드를 축으로 사용하지
않는 독립 캐시에는 기존과 같은 종류의 새 숫자나 텍스트를 추가할 수 있습니다.
기존 항목 인덱스는 유지하며, 필요한 캐시 메타데이터와 선택한 레코드·결과
값만 바꿉니다. 제어 문자나 OOXML 이스케이프를 포함하는 새 텍스트, 논리값,
수식과 공유 캐시 갱신을 거절하면 기존 파일이 유지됩니다.
원본을 그대로 두고 배치를 바꾸려면 그 리비전에서 독립 `configure_pivot`
작업에 `sheet`와 `pivot: {rows, columns, values, filter, aggregate}`를 전달합니다.
필드 변경은 Foloom에서 만든 지원 보고서에 적용됩니다.

## 변환 정책

기존 PPT 가져오기는 [로컬 명령줄](ppt-import.md)에서 제공합니다. 다른 변환은 표의 인수 기준을 따릅니다. 각 방향마다 원본, 대상,
engine, license, 예상 손실, 검증 증거를 기록한 뒤 노출합니다. 외부 service를 쓰면
별도의 데이터 처리 결정이 필요합니다.

| 후보 | 상태 | 주요 인수 기준 |
| --- | --- | --- |
| DOCX에서 PDF | 지원 본문의 인쇄 미리보기와 PDF 저장 | 용지와 글꼴, 표와 그림, 선택 가능한 텍스트 |
| PPTX에서 PDF | Impress로 저장 리비전의 슬라이드를 변환 | [PPTX 출력](pptx-editing.md)의 슬라이드 순서·크기·배경 및 노트·재생 제한 |
| XLSX에서 PDF | 저장본의 인쇄 설정 목록과 Calc PDF 미리보기·다운로드 | [XLSX 인쇄](xlsx-print.md)의 지원 수식, 인쇄 요소 및 원본 앱 차이 |
| HWPX에서 PDF | 연구 | 한글, font 가용성, table layout, 가능한 engine |
| HWP에서 HWPX | 연구 | 가능성, 원본 보존, 손실 보고 |
| PDF에서 편집 가능한 DOCX/HWPX | 연기 | 원본 복원이 아닌 파생 문서임을 명시 |

## Fixture와 릴리스 Gate

각 fixture에 출처, 생성 앱과 버전, 재배포 권리, 내용 목록, 예상 결과를 기록합니다.
비공개 사용자 문서를 corpus에 넣지 않고 항상 복사본을 사용합니다.

| 형식 | 필수 corpus | 초기 release gate |
| --- | --- | --- |
| XLSX | 생성기, LibreOffice, Excel 파일과 수식, drawing, 고급 규칙, 대형 sheet | 지원 편집의 save 및 reopen, 관련 없는 기능 보존, 호스트 workflow 기록 |
| DOCX | Word와 LibreOffice, 한글 및 Latin, table, section, note, media | Word에서 단순 생성 및 구조 편집 reopen, untouched part 보존, 차이 기록 |
| PPTX | PowerPoint와 LibreOffice, theme, master, 혼합 text, media, note | PowerPoint에서 지원 object 및 slide 편집 reopen, relationship 보존 |
| HWPX | 버전이 알려진 Hancom 파일, 한글, table, section, control | Hancom Office에서 생성과 제한 편집 reopen, 미지원 control 명시 |
| binary HWP | 허가된 Hancom fixture | 지원 승격 전 연구 보고, 원본 쓰기 금지 |
| PDF | text, scan, annotation, form, restricted 예시 | 독립 viewer에서 지원 작업 reopen, 시각 및 구조 검사 |

모든 adapter에서 잘못된 입력, 거부 batch, stale revision, 저장 실패, resource 제한,
미지원 내용 옆의 관련 없는 편집을 검증합니다. 구조와 화면 결과를 따로 비교하고
fixture별 시각 tolerance를 결과 확인 전에 정합니다.

## DOCX 상세 기준

MCP `create_docx`, `open_docx`, `get_docx`, `apply_docx_operations`,
`restore_docx_history`와 브라우저가 같은 DOCX 세션을 사용합니다. 문단과
텍스트 구간, 단순 표, 기본 서식, 목록, 구역과 지원 개체를 리비전 단위로
편집하고 확정 이력으로 실행 취소와 다시 실행을 할 수 있습니다. 저장 가능
대상과 보존 조건, 각 기능의 예외는 [DOCX 편집 계약](docx-editing.md)에
기록합니다.

변경 범위 바깥의 XML과 관련 없는 part는 합성·외부 편집기 corpus로 비교합니다.
LibreOffice 호환성 증거와 Microsoft Word 직접 저장 상태는
[DOCX 품질 기록](docx-quality.md)에서 확인할 수 있습니다.
