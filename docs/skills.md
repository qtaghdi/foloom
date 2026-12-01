# Foloom 스킬 카탈로그

저장소를 열면 `.agents/skills/`의 스킬을 사용할 수 있습니다. 편집기 사용자용
`$foloom`은 macOS의 `foloom mcp install`로 함께 설치됩니다. 개발용 카탈로그는 저장소에서 사용합니다.

## Foloom 전용

- [`foloom`](../.agents/skills/foloom/SKILL.md) · 열린 문서나 지정한 파일을 MCP로 읽고 수정합니다.
- [`document-workspace-architecture`](../.agents/skills/document-workspace-architecture/SKILL.md) · 형식 어댑터, 저장 경계, 전송과 UI의 책임을 설계합니다.
- [`document-editor-ui`](../.agents/skills/document-editor-ui/SKILL.md) · 실제 브라우저에서 문서 편집 및 저장 상태를 확인합니다.
- [`xlsx-compatibility-qa`](../.agents/skills/xlsx-compatibility-qa/SKILL.md) · XLSX 호환성 자료를 기준으로 저장·재열기를 검사합니다.
- [`foloom-docx-editing`](../.agents/skills/foloom-docx-editing/SKILL.md) · DOCX의 편집 범위, 구조, 서식과 이력을 변경합니다.
- [`foloom-presentation-editing`](../.agents/skills/foloom-presentation-editing/SKILL.md) · PPT 변환 및 PPTX 슬라이드·개체·관계 작업을 수정합니다.
- [`foloom-xlsx-editing`](../.agents/skills/foloom-xlsx-editing/SKILL.md) · 워크시트, 수식, 개체 및 Excelize 저장 동작을 수정합니다.
- [`foloom-ooxml-preservation`](../.agents/skills/foloom-ooxml-preservation/SKILL.md) · 대상 XML과 패키지 보존을 검증합니다.
- [`foloom-mcp-transport`](../.agents/skills/foloom-mcp-transport/SKILL.md) · MCP, HTTP, 브라우저 진입점과 문서 격리를 검증합니다.
- [`foloom-document-qa`](../.agents/skills/foloom-document-qa/SKILL.md) · 브라우저, MCP, LibreOffice 및 실제 Office 호환성 증거를 정리합니다.
- [`foloom-release`](../.agents/skills/foloom-release/SKILL.md) · 빌드, 패키지, 설치 스킬, 원격 병합과 배포 증거를 확인합니다.
- [`foloom-brand-maintenance`](../.agents/skills/foloom-brand-maintenance/SKILL.md) · 로고와 워드마크, 실제 헤더, favicon, README와 패키지를 함께 갱신합니다.

## Oddmash-AI에서 가져온 방법

[Oddmash-AI 카탈로그](https://github.com/Oddmash/oddmash-ai/tree/87a1fd7500763d3a2e7d5c3a34d3e117ab1d1f7b/catalog)의
고정 리비전에서 27개 스킬과 필요한 Markdown 참고 자료를 가져왔습니다.
저작권과 [MIT 라이선스](licenses/oddmash-ai-mit.txt)를 유지합니다.
Foloom의 계정·언어·릴리스 경계를 먼저 적용하고 Git, 리뷰 및 릴리스 작업법을 이 저장소에 맞췄습니다.

업스트림을 갱신할 때는 고정 리비전, 제외 항목, 원래 라이선스와 로컬 수정 내용을 확인합니다.
가져온 카탈로그에는 실행 스크립트나 별도 로고·캐릭터 자산이 포함되지 않습니다.

| 분야 | 스킬 |
| --- | --- |
| 개발 및 검토 | [technical-architecture](../.agents/skills/oddmash-technical-architecture/SKILL.md), [git-workflow](../.agents/skills/oddmash-git-workflow/SKILL.md), [code-review-collaboration](../.agents/skills/oddmash-code-review-collaboration/SKILL.md), [quality-assurance](../.agents/skills/oddmash-quality-assurance/SKILL.md), [security-privacy](../.agents/skills/oddmash-security-privacy/SKILL.md), [release-management](../.agents/skills/oddmash-release-management/SKILL.md), [platform-delivery](../.agents/skills/oddmash-platform-delivery/SKILL.md), [web-delivery](../.agents/skills/oddmash-web-delivery/SKILL.md) |
| 제품과 문서 | [product-planning](../.agents/skills/oddmash-product-planning/SKILL.md), [ux-design](../.agents/skills/oddmash-ux-design/SKILL.md), [accessibility](../.agents/skills/oddmash-accessibility/SKILL.md), [internationalization](../.agents/skills/oddmash-internationalization/SKILL.md), [developer-documentation](../.agents/skills/oddmash-developer-documentation/SKILL.md), [discoverability](../.agents/skills/oddmash-discoverability/SKILL.md), [sharing-distribution](../.agents/skills/oddmash-sharing-distribution/SKILL.md), [copyright-licensing](../.agents/skills/oddmash-copyright-licensing/SKILL.md) |
| 브랜드와 화면 | [brand-design](../.agents/skills/oddmash-brand-design/SKILL.md), [logo-design](../.agents/skills/oddmash-logo-design/SKILL.md), [visual-clarity](../.agents/skills/oddmash-visual-clarity/SKILL.md), [visual-media](../.agents/skills/oddmash-visual-media/SKILL.md) |
| 편집기 모션 | [motion-design](../.agents/skills/oddmash-motion-design/SKILL.md), [motion-implementation](../.agents/skills/oddmash-motion-implementation/SKILL.md), [motion-content-transition](../.agents/skills/oddmash-motion-content-transition/SKILL.md), [motion-entrance-reveal](../.agents/skills/oddmash-motion-entrance-reveal/SKILL.md), [motion-feedback](../.agents/skills/oddmash-motion-feedback/SKILL.md), [motion-layout-transition](../.agents/skills/oddmash-motion-layout-transition/SKILL.md), [motion-microinteraction](../.agents/skills/oddmash-motion-microinteraction/SKILL.md) |

## 적용 시점이 남은 업스트림 스킬

- `oddmash-community-management` · 커뮤니티 운영 채널과 관리 범위가 없습니다.
- `oddmash-dashboard-design` · 별도 운영 대시보드를 제공하지 않습니다.
- `oddmash-monetization` · 결제나 과금 흐름이 없습니다.
- `oddmash-product-growth` · 성장 실험과 지표 수집은 현재 범위 밖입니다.
- `oddmash-product-marketing` · 공개 마케팅 캠페인 운영은 현재 범위 밖입니다.
- `oddmash-service-operations` · 호스팅 운영·온콜·서비스 배포 경계가 없습니다.
