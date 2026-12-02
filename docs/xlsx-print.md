# XLSX 인쇄와 PDF

통합 문서에서 **인쇄·PDF**를 열면 저장한 문서의 인쇄 대상, 영역, 용지 방향,
배율 또는 페이지 맞춤, 반복 제목을 확인할 수 있습니다. **PDF 만들기**로
PDF를 준비한 뒤 **PDF 미리보기** 또는 **PDF 다운로드**를 선택합니다.
마지막으로 저장한 리비전이 사용되며 문서를 수정한 창이 있다면 닫고 다시 열어
최신 설정과 값을 확인합니다.

로컬 LibreOffice Calc와 브라우저 PDF 뷰어를 사용합니다. LibreOffice가 설치된
컴퓨터는 명령줄에서도 새 파일로 출력할 수 있습니다.

```sh
foloom print-xlsx "/absolute/path/report.xlsx" "/absolute/path/new-report.pdf"
```

Foloom은 리비전·원본 바이트를 확인하고 독립된 임시 복사본에서만 PDF를 생성합니다.
명령줄은 이미 있는 PDF 경로를 덮어쓰지 않습니다. 출력은 현재 저장된 인쇄 영역,
반복 제목, 페이지 나눔을 Calc에서 해석합니다. 인쇄 영역을 따로 지정하지 않은
표시 시트는 Calc가 사용한 영역을 출력합니다.

출력 복사본에서 계산하는 수식의 결과는 PDF에서 확인합니다. SUM, IF와 기본
산술 같은 로컬 수식이 이번 지원 범위입니다. 고급·간접 수식, 외부 링크, 데이터
연결, 매크로와 내장 개체가 감지되면 원본 앱에서 인쇄하도록 안내합니다. 그림과
차트는 원본 앱과 페이지 출력이 다를 수 있어 미리보기에서 확인합니다. 변환에는
임시 LibreOffice 프로필을 사용하고 링크 자동 갱신과 활성 콘텐츠 실행을
비활성화합니다. [Calc 링크 갱신 옵션](https://help.libreoffice.org/latest/en-GB/text/shared/optionen/01060300.html)

## QA

[공통 Office QA 목록](https://github.com/qtaghdi/foloom/blob/main/docs/office-qa-checklist.md)을 따릅니다. 합성 통합 문서에서
영역, 반복 제목, 배율, 가로 용지, 지원 수식 결과와 출력 범위 밖 데이터의 제외를
확인합니다. Microsoft Excel 인쇄 결과와의 직접 비교는 [#343](https://github.com/qtaghdi/foloom/issues/343)의
실제 환경 증거를 사용합니다.

Calc 26.8 후보에서 수동 나눔이 있는 합성 파일을 출력했습니다. 첫 두 페이지는
A4 가로 방향과 반복 제목을 유지했고, 세 번째 페이지에는 별도 인쇄 영역이 없는
표시 시트의 사용 영역이 나왔습니다. 첫 시트의 인쇄 영역 밖 데이터는 제외됐고,
오래된 캐시 11은 출력 복사본에서 42로 재계산됐습니다. Chromium에서 저장본
설정 확인과 PDF 다운로드를 실행했고 원본 XLSX의 바이트가 같았습니다.
