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

## 환경과 기능의 후속 검증

- 활성화된 Word·Excel·PowerPoint에서 편집하고 별도 사본을 저장·재열기하는
  [#304](https://github.com/qtaghdi/foloom/issues/304),
  [#343](https://github.com/qtaghdi/foloom/issues/343),
  [#347](https://github.com/qtaghdi/foloom/issues/347)의 확인이 남아 있습니다.
- 운영체제 일본어·중국어 IME와 물리 모바일 기기의 입력·선택 검증은
  [#305](https://github.com/qtaghdi/foloom/issues/305)에서 추적합니다.
- 인쇄는 로컬 렌더링입니다. 앱별 글꼴·레이아웃 일치 여부는 검증할 문서에
  따라 별도로 판단합니다.
