# Office 형식 QA 체크리스트

[형식 지원표](format-support.md)와 [진행 근거](release-evidence/office-formats-roadmap-2026-12-02.md)를
함께 사용합니다. 후보마다 커밋, 브라우저 및 로컬 앱 버전, 테스트 파일 출처·해시와
결과를 남깁니다. 합성 파일에서 읽기, 직접 수정, 재저장과 재열기를 각각 확인합니다.

## 실행 결과 기록

검증 사례마다 후보 커밋과 테스트 파일의 이름·출처·SHA-256을 기록합니다.
원본과 출력 사본의 해시를 따로 남기고 변경이 예상되는 부분은 셀·문단·슬라이드
또는 OOXML 구성 파일 이름으로 적습니다. 편집 도중 저장한 중간 파일도 같은
방식으로 식별합니다.

| 기록 | 남길 값 |
| --- | --- |
| 실행 환경 | 앱 이름·버전, OS, 브라우저 창 크기 또는 실기기 모델 |
| 사용자 동작 | 브라우저, MCP, 외부 앱 중 실제로 사용한 진입점과 확인한 순서 |
| 저장과 재열기 | 화면의 값·배치, 기대한 변경과 유지할 부분, 복구 안내나 거절 여부 |
| 판정 | 통과·실패·환경 미확보와 재현 자료 또는 후속 이슈 링크 |

다른 앱에서 다시 저장해서 생긴 정규화는 Foloom이 저장한 변경과 구분합니다.
Microsoft 앱에서 직접 편집이 불가능하면 해당 열에 환경 미확보를 기록하고,
LibreOffice 결과와 실제 OS 입력기·실기기 결과에도 각각의 환경을 남깁니다.
[이번 형식별 기록](release-evidence/office-formats-roadmap-2026-12-02.md)을 참고합니다.

## 공통 승인

- [ ] 작업 공간에서 각 형식의 열기와 새 문서, 모바일 파일 도구, 탭 이동과 접근성 키보드를 확인합니다.
- [ ] 초안·네트워크 실패·오래된 리비전·외부 저장·보호에서 원본, 확정 이력과 편집 중 입력을 확인합니다.
- [ ] 지원되는 편집을 브라우저와 MCP의 실제 진입점에서 저장·다운로드·재열기합니다. 버전과 문제 없던 부분을 비교합니다.
- [ ] Chromium에서 데스크톱·노트북·모바일 폭과 모션 감소, 키보드 탐색·포커스 복귀를 확인합니다.
- [ ] LibreOffice를 사용할 수 있는 환경에서 작성된 사본을 Writer·Calc·Impress로 다시 열고, 가능한 경우 별도 사본으로 다시 저장합니다.
- [ ] GitHub 통합 검사, 내장 UI와 MCP App, 깨끗한 후보 패키지에서 공백이 포함된 경로를 확인합니다.

```sh
FOLOOM_TEST_LIBREOFFICE=1 make verify web-test docx-compatibility-test compatibility-test \
  office-compatibility-test package-test package-smoke release-package-test
```

## 형식별 검사

| 형식과 사용 시나리오 | 확인 항목 | 상세 기준 |
| --- | --- | --- |
| DOCX 본문과 검토 | 문단·표·서식·목록·구역·참조, 초안 및 저장 이력, 문서 보호, 차트와 수식, Writer 재저장 | [DOCX 품질 검증](docx-quality.md) |
| DOCX 구조 수식 | 지원 본문 인라인 분수·제곱근·행렬·중첩 수식의 선택·삭제·재열기·실행 취소, 앞뒤 run과 보호된 수식·범위, Writer PDF와 재저장 | [고급 개체 QA](docx-quality.md#고급-개체-qa) |
| DOCX 인라인 텍스트 상자 | 지원 상자의 크기 유지, 전용 문단 이동, 상자만 삭제 및 실행 취소, 혼합 문단의 앞뒤 텍스트, Writer의 고정 출력 크기와 대체 표현 유지 | [DOCX 품질 검증](docx-quality.md) |
| DOCX 선 및 부동 도형 | Chrome의 기본 선 크기 변경·삭제 및 정확한 실행 취소, Writer PDF·DOCX에서 대상과 비교 선을 대조합니다. 브라우저·MCP에서 지원 부동 도형의 위치만 이동하고, Writer가 재저장한 대체 선의 읽기 전용 표시와 쓰기 거절을 확인합니다. | [DOCX 편집](docx-editing.md) |
| DOCX 가져온 도형 그룹 | 읽기 전용 하위 개체 순서·좌표 틀·문구·감싸기, 브라우저와 MCP에서 그룹 변경 거절 및 주변 편집 시 DrawingML·테마·VML 원본 유지, Writer 재저장 차이 확인 | [DOCX 편집](docx-editing.md) |
| DOCX 조판 PDF | 브라우저·CLI에서 저장된 리비전, 혼합 용지와 실제 쪽 수·머리글·쪽 번호, 기존 출력 경로 보호, 실행 가능한 필드 거절 | [DOCX 편집](docx-editing.md) |
| DOCX 구역·본문 분리 | 명시적 단 나눔의 실제 배치, 혼합 run·구역 끝 문단 분리·병합과 sectPr 유지, 끝 쪽·단 나눔은 오른쪽에 두고 앞 쪽 나눔은 왼쪽에 두는 분리, 스타일 나눔의 중복 방지, 커서 복원, 번호 재시작과 홀짝 빈 쪽, Writer PDF와 재저장 및 실행 취소 | [DOCX 편집](docx-editing.md) |
| DOCX 연속·다음 단 구역 | 용지 설정이 같은 단일 단의 같은 쪽 이어쓰기, 다음 물리적 쪽과 뒤따르는 홀짝 빈 쪽, 구역 변경·재열기·실행 취소 및 Writer PDF | [DOCX 편집](docx-editing.md) |
| DOCX 날짜 필드 | 세 가지 숫자 형식, UTC 날짜 갱신, 지원하지 않는 코드의 저장 거절, Writer 재저장 뒤 필드와 표시 비교, 지원 복합 필드의 명령·서식 보존 | [DOCX 편집](docx-editing.md) |
| DOCX Writer의 부동 그림 | Writer에서 재저장한 위아래 감싸기 그림의 가로·세로 위치 변경, 감싸기·그림 파일·관계 유지, Chrome 재열기·실행 취소, MCP 범위 밖 요청 거절, Writer PDF에서 그림과 뒤 문단의 좌표 비교 | [DOCX 품질 검증](docx-quality.md) |
| DOCX 표의 그림과 캡션 | 같은 셀에서 그림과 번호 캡션을 함께 이동하고, 옆 셀·외부 번호 순서·그림 관계·원본 바이트 및 Writer 재저장 확인 | [DOCX 편집](docx-editing.md) |
| DOCX 원격 서식과 스타일 | 두 Chrome 탭의 run 분리 후 안정된 문단 커서, 가져온 문단·글자 스타일의 독립 글꼴, 서식 커서의 라틴 문자와 한글, 상속·직접 서식·Writer 재저장 확인 | [DOCX 품질 검증](docx-quality.md) |
| DOCX 목록·소수점 탭 | 가져온 스타일의 목록 ID와 직접 단계의 조합, 여러 항목과 하위 항목의 이동·재번호·실행 취소, 번호 재개·해제, 사용자 지정 목록의 번호 기준점과 탭·줄바꿈 위치, 영문·독문 소수점, 좁은 화면 및 Writer PDF의 실제 정렬 확인 | [DOCX 품질 검증](docx-quality.md) |
| DOCX 참조와 검토 | Writer의 복합 REF·PAGEREF와 북마크 이동·갱신·연결 해제, 평문·북마크 연결 목차 제목 갱신과 기존 쪽 번호 보존, 링크 안 PAGEREF의 명령과 결과 보존 및 다른 북마크 대상·잠금 거절, Word의 분할 참조 명령과 숨은 북마크 및 결과 서식, 여러 본문 문단의 주석 범위, 이동·분리 후 이전 AI 검토 위치와 활동 목록의 본문 노출 여부, Writer 재저장과 원본 보존 | [DOCX 편집](docx-editing.md) |
| DOCX 콘텐츠 컨트롤 | 날짜 표시 형식과 날짜·드롭다운의 삭제 잠금 및 값 잠금을 구분하고, 내용 잠금 거절, ID·값 보존과 Writer 분할 텍스트 재편집, 확인된 사용자 XML과 표시 텍스트의 동시 저장·실행 취소 및 공유 바인딩 거절 | [DOCX 품질 검증](docx-quality.md) |
| DOCX 확인란 | 데스크톱·좁은 브라우저와 MCP에서 생성·상태 전환·실행 취소, 잠금·오래된 상태 거절, Writer PDF 표시와 재저장한 확인란 재편집 | [DOCX 품질 검증](docx-quality.md) |
| DOCX 반복 구역 | 데스크톱·좁은 브라우저와 MCP에서 제목·초기 항목으로 구역 추가, 텍스트 수정, 복제, 삭제 및 실행 취소 검증. 복제 ID·서식과 원래 DOCX 구조를 확인하고 Writer 재저장 시 텍스트와 반복 구역 구조를 따로 대조 | [DOCX 품질 검증](docx-quality.md) |
| DOCX SmartArt | 빈 문서에서 기본 프로세스 작성과 실행 취소, 2·12단계 경계, Word의 기본 프로세스 인식과 문구 표시, Basic Process의 형제 순서, Hierarchy의 부모·자식 관계, 잘못된 연결의 목록 복귀, 인접 본문 편집 시 그림 관련 part 보존, Basic Process 논리·표시 문구 동시 수정, 마지막 단계 추가·삭제, 단계·화살표 배치와 실행 취소, Writer PDF 및 재저장 뒤 재열기 | [DOCX 품질 검증](docx-quality.md) |
| DOCX 내장 Office 개체 | 미리보기, 별도 사본 다운로드, 동종 아이콘 패키지 교체와 실행 취소, 공유·미지원 개체 보호 | [DOCX 편집](docx-editing.md) |
| DOCX 판본 비교 | 저장된 원본·개정판을 읽어 별도 추적 변경 사본을 만들고 두 파일의 해시, 삭제·삽입 및 자동 대응이 모호한 범위를 확인 | [DOCX 편집](docx-editing.md) |
| DOCX 메일 머지 | 로컬 CLI에서 CSV와 이름 있는 XLSX 시트의 대응을 미리 보고, 중복·누락을 거절한 뒤 100행·64열 범위에서 본문 및 표의 지원 필드 사본을 생성하여 Writer에서 다시 저장 | [DOCX 편집](docx-editing.md) |
| XLSX 표 계산과 출력 | 셀·수식·격자, 잠긴 셀, 규칙과 표시, 외부 데이터, 실행 취소와 계산 캐시, 인쇄 영역·반복 제목·배율 | [XLSX 체크리스트](xlsx-release-checklist.md) |
| XLSX 유효성과 조건부 서식 | 기존 범위와 겹치는 규칙, 같은 시트 원본 또는 다른 시트의 통합 문서 이름과 대상의 동시 수정, 지원 목록·정수·소수 위반, 숫자 비교·RGB 채우기·순위·실행 취소, Calc 재저장 후 범위·조건·색과 순위 비교 | [XLSX 체크리스트](xlsx-release-checklist.md) |
| XLSX 차트 | 실제 참조와 값 캐시 저장, 같은 시트의 기존 그림·차트 보존, 브라우저·MCP 계열 재지정, 실행 취소와 Calc 재열기 | [형식별 지원표](format-support.md) |
| XLSX 그림 | 기준 셀과 PNG·JPEG 크기, 같은 시트의 기존 그림·차트 보존, 중복 기준 셀과 공유 드로잉 쓰기 거절, 다른 시트의 그림·차트 원본과 실행 취소, Calc 재저장 | [형식별 지원표](format-support.md) |
| XLSX 구조화 표 | 저장된 헤더, 표의 범위·열·텍스트 필터 선택과 해제, 행 숨김, 숫자·문자 정렬과 끝 행 변경, 기존 표 겹침 거절, 실행 취소·다시 실행, Calc 재저장 | [XLSX 체크리스트](xlsx-release-checklist.md) |
| XLSX 로컬 피벗 | 필드 배치와 합계·개수, 빈 대상 시트와 사용자 행 속성, 같은 파일의 독립 보고서 및 원본 보존, 원본 표 범위 변경 뒤 새로 고침, 참조 수식 캐시와 최신 리비전 검사, 원본 편집 뒤 Foloom·Calc 새로 고침, 브라우저·MCP에서 행·열·값·필터·집계 변경 및 Calc 재저장, 편집·외부 피벗의 원본 보존 | [형식별 지원표](format-support.md) |
| PPTX 편집과 이력 | 슬라이드 순서, 텍스트·개체의 지원 편집, 테마·마스터와 연결 part, 같은 세션의 저장 이력, 혼합 글자와 회전·자르기·중첩 그룹 미리보기, Impress 재저장 | [PPTX 편집](pptx-editing.md) |
| PPTX 레이아웃과 발표 | 선택한 레이아웃으로 네이티브 제목·본문 자리 표시자를 만들고 호환 레이아웃 전환 뒤 Impress에서 자리 표시자 배치 및 노트 보존 확인, 직접 배경과 테마 강조색의 상속·공유 거절, Impress에서 마스터 제목의 기본 라틴 글꼴과 개별 제목 서식 비교, 공통 문구를 표시하는 장과 마스터 도형을 숨기는 장의 차이 비교, 슬라이드·마스터·노트 원본 부분 비교, 이전·다음 키와 닫을 때 포커스 복귀, 발표자 노트가 관객 창에 나오지 않는지 확인 | [PPTX 편집](pptx-editing.md) |
| PPTX 슬라이드 PDF | 저장 리비전의 슬라이드 순서·페이지 크기·배경, 원본 해시, 출력에 제외되는 노트·재생 안내와 외부 관계 거부 | [PPTX 편집](pptx-editing.md) |
| 기존 PPT 가져오기 | 원본 해시, 새 PPTX의 슬라이드와 텍스트 및 다시 저장 결과 | [PPT 가져오기](ppt-import.md) |

## 직접 환경 증거

[Calc·Impress의 반복 검사와 Excel·PowerPoint·호스트 직접 검증 절차](office-native-qa.md)를
사용합니다.

| 구분 | 필요한 환경과 기록 |
| --- | --- |
| Microsoft Office | 활성화된 Word·Excel·PowerPoint에서 해당 기능을 편집하고 별도 사본으로 저장·재열기합니다. 복구 여부와 파일·시각 차이를 기록합니다. [Word #304](https://github.com/qtaghdi/foloom/issues/304) · [Excel #343](https://github.com/qtaghdi/foloom/issues/343) · [PowerPoint #347](https://github.com/qtaghdi/foloom/issues/347) |
| OS 입력기와 실기기 | 일본어·중국어 입력기의 후보 선택·취소·확정, 모바일 실기기의 키보드·선택·저장과 원격 충돌을 확인합니다. [#305](https://github.com/qtaghdi/foloom/issues/305) |
| 호스트 | 실제 Codex·Claude 호스트, 브라우저 대체 화면과 MCP 호출 환경을 구분해 기록합니다. [호스트 호환성](host-compatibility.md) |

각 판정에서 `통과`, `실패`, `환경 미확보`와 함께 사용한 환경을 기록합니다.
LibreOffice 재저장, Chromium 터치·IME 에뮬레이션, MCP 프로토콜 결과는
각각 해당 검사의 근거로 사용합니다.
