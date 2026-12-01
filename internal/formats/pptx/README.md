# 생성용 PPTX

`starter.pptx`는 이 저장소의 합성 원본 `starter.fodp`에서 LibreOfficeDev
Impress 26.8.0.0.alpha0으로 만든 새 파일 템플릿입니다. 제목과 내용 텍스트
상자만 포함하며 사용자 파일을 사용하지 않았습니다. 폴룸은 생성 시 이 파일을
내장하므로 편집기에서 새 파일을 만들 때 LibreOffice가 필요하지 않습니다.

```bash
soffice --headless --convert-to 'pptx:Impress MS PowerPoint 2007 XML' starter.fodp
```
