# PowerPoint 97–2003 파일 가져오기

설치된 LibreOffice Impress로 기존 `.ppt`를 변환해 새 `.pptx` 파일을 만듭니다.
LibreOffice의 `soffice` 실행 파일을 PATH에 추가하세요. macOS에서 기본 위치인
`/Applications/LibreOffice.app`에 설치한 경우 폴룸이 앱을 찾습니다.

```sh
foloom convert-ppt "/absolute/path/기존 발표.ppt" "/absolute/path/가져온 발표.pptx"
```

출력 폴더가 있어야 하며 새 파일 이름을 사용해야 합니다. 폴룸은 원본의 임시
복사본을 변환하고 PPTX 구조를 검사한 뒤 새 파일을 저장합니다. 원본 PPT와 이미
있는 파일은 그대로 유지합니다. 변환에 실패하면 지정한 위치에 새 파일을 만들지
않습니다. 변환 입력과 출력은 각각 100 MiB까지 지원하며, 변환에는 1분 제한을
적용합니다.

변환은 사용자가 명령을 실행할 때만 로컬에서 진행합니다. 임시 LibreOffice
프로필은 매크로 실행과 활성 내장 개체를 비활성화하도록 설정합니다. 새 파일을
열어 글꼴, 배치, 전환 효과, 애니메이션과 내장 개체를 확인하세요. 오래된 글꼴이나
LibreOffice가 지원하지 않는 기능은 변환 과정에서 바뀌거나 빠질 수 있습니다.
PowerPoint 95 이전 파일, 암호가 걸린 파일, 원본 PPT 형식 편집 및 저장은 지원
범위 밖입니다.

## 검증

[공통 Office QA 목록](office-qa-checklist.md)에 후보와 가져오기 결과를 기록합니다.

`testdata/ppt/import-source.fodp`는 이 저장소에서 작성한 한국어·영어 혼합
텍스트 한 장짜리 합성 자료입니다. 아래 명령은 LibreOffice로 PPT를 생성하고
폴룸 명령으로 가져온 뒤, LibreOffice Impress에서 PPTX를 다시 읽어 새 PPTX로
저장합니다. 두 PPTX의 슬라이드 텍스트와 원본 PPT의 SHA-256을 확인합니다.

```sh
FOLOOM_TEST_LIBREOFFICE=1 go test ./cmd/foloom -run TestConvertPPTWithLibreOffice -v
```

이 검증은 LibreOffice의 로컬 헤드리스 가져오기와 저장 경로에 해당합니다.

두 장의 발표자 노트 자료와 세 장의 이미지 자료도 별도로 가져왔습니다.
Impress 재저장 뒤 슬라이드 순서, 한글 제목과 이미지 바이트를 비교했습니다.
가져온 노트는 Foloom MCP로 편집하고 Impress에서 다시 저장했습니다.
원본 PPT 해시와 노트 편집의 실행 취소 결과를 확인했습니다.
