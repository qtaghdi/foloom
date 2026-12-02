# 폴룸 · Foloom

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/foloom-wordmark-inverse.svg">
  <img src="docs/brand/foloom-wordmark.svg" width="276" alt="폴룸 Foloom">
</picture>

**내 컴퓨터의 문서 작업대**

DOCX, XLSX, PPTX를 한곳에서 열고 파일 탭으로 전환하세요. 편집 내용과 저장 상태를
확인하고 결과를 원래 형식으로 내려받을 수 있습니다. 필요하면 같은 파일의 작업을
MCP로 연결한 AI 에이전트에게 맡길 수 있습니다.

## 빠른 시작

Go 1.25 이상과 pnpm 11.9를 준비한 뒤 저장소에서 실행합니다.

```bash
make web-install
make build
./bin/foloom -workspace
```

1. 터미널에 표시된 브라우저 링크로 작업 공간을 엽니다.
2. 파일 도구에서 파일을 선택하거나 빈 DOCX, PPTX, XLSX 문서를 만듭니다.
3. 편집하고 저장한 뒤, 작업 복사본을 보관하려면 다운로드합니다.

브라우저에서 선택하거나 새로 만든 파일은 작업 복사본으로 열립니다. 원본에
직접 저장하려면 신뢰할 수 있는 문서의 절대 경로를 지정해 엽니다.

```bash
./bin/foloom '/absolute/path/to/workbook.xlsx'
./bin/foloom -check '/absolute/path/to/presentation.pptx'
```

`-check`는 파일을 검사하고 종료합니다. 터미널에 출력된 브라우저 접속 링크와
MCP 인증 정보는 현재 사용자만 접근할 수 있게 보관하세요.

## 형식별로 할 수 있는 일

| 형식 | 지원하는 작업 | 상세 안내 |
| --- | --- | --- |
| **Word · DOCX** | 새 문서, 본문·표·기본 서식 편집, 지원하는 그림과 개체, 두 판본 비교, 로컬 메일 머지, Writer 조판 PDF | [DOCX 편집](docs/docx-editing.md) |
| **PowerPoint · PPTX** | 슬라이드 구성, 레이아웃과 자리 표시자, 공통 마스터 문구, 발표자 노트와 Impress PDF | [PPTX 편집](docs/pptx-editing.md) |
| **PowerPoint · PPT** | LibreOffice로 원본을 보존하며 편집용 PPTX로 가져오기 | [기존 PPT 가져오기](docs/ppt-import.md) |
| **Excel · XLSX** | 새 통합 문서, 셀·수식·서식, 시트 관리, 유효성 검사·기본 조건부 서식, 표 기반 피벗, Calc 인쇄 미리보기와 PDF | [형식별 지원표](docs/format-support.md) |

워크시트 참조나 슬라이드 관계를 안전하게 유지하기 어려운 편집은 저장 전에
거부됩니다. Writer, Impress, Calc에서 대표 파일의 재저장과 재열기를 검증했고,
Microsoft Word, PowerPoint, Excel의 직접 편집·재저장 검증은 별도 이슈에서
추적합니다. 소스는 공개되어 있으며 바이너리는 로컬 알파 빌드로 사용합니다.

## AI 에이전트 연결

macOS에서는 로컬 바이너리가 Codex와 Claude Desktop의 MCP 설정과
사용자용 `$foloom` 스킬을 설치합니다.

```bash
./bin/foloom mcp install
```

클라이언트를 다시 열고 절대 문서 경로와 작업을 지정합니다. 예를 들어 Codex에서
`$foloom`을 호출하고 통합 문서의 특정 시트에 저장된 수식을 확인하도록 요청할 수
있습니다. Host용 stdio 서버는 `./bin/foloom -transport stdio`로 시작합니다.
별도 연결 및 마이그레이션은 [시작 안내](docs/getting-started.md)와
[이름·설치 마이그레이션](docs/foloom-migration.md)을 참고하세요.

## 개발과 검증

| 경로 | 책임 |
| --- | --- |
| `apps/web-editor` | Solid 기반 작업 공간과 문서 편집기, Univer 스프레드시트 어댑터 |
| `internal/formats` | 형식별 검사, 리비전, 저장과 호환성 |
| `internal/transport/httpapi` | HTTP, MCP, 편집 이벤트, 내장 UI |
| `.agents/skills` | Foloom 개발용 스킬과 Oddmash-AI 재사용 가이드 |

```bash
make verify
make docx-compatibility-test compatibility-test
make release-package-test
```

[아키텍처](https://github.com/qtaghdi/foloom/blob/main/docs/architecture.md) ·
[기여 방법](https://github.com/qtaghdi/foloom/blob/main/CONTRIBUTING.md) ·
[개발 스킬 카탈로그](https://github.com/qtaghdi/foloom/blob/main/docs/skills.md) ·
[브랜드 자산](docs/brand.md)

Foloom 소스는 [Apache-2.0](https://github.com/qtaghdi/foloom/blob/main/LICENSE)으로
제공합니다. 가져온 Oddmash-AI 스킬에는 별도 MIT 라이선스가 적용됩니다.
[제3자 고지](https://github.com/qtaghdi/foloom/blob/main/docs/third-party-notices.md)
