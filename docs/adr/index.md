# 결정

아키텍처와 운영 결정 기록. 번호는 작성 시점 순이며, 새 결정은 다음 번호를 이어서 쓴다.

* [SSH Git-Pull 배포](0001-ssh-git-pull-deployment.md) - 폐기. GitHub Actions 배포 경로를 제거하고 검증 전용으로 전환한다.
* [공통 데이터 서비스](0002-shared-data-services.md) - PostgreSQL 컨테이너 1개와 Redis 컨테이너 1개를 운영하고, 향후 서비스별 논리 격리를 적용한다.
* [Docker 재시작 복구](0003-docker-restart-recovery.md) - Docker daemon boot enablement와 `restart: unless-stopped`를 사용한다.
* [Jenkins 내부 배포](0004-jenkins-deployment.md) - VPS 내부 Docker Jenkins가 webhook으로 배포를 실행한다. ADR 0020·0021로 폐기되었다.
* [서브도메인 라우팅](0005-subdomain-routing.md) - 초기 라우팅은 path prefix 대신 서브도메인을 사용한다.
* [Jenkins가 VPS에서 이미지를 빌드한다](0006-jenkins-builds-on-vps.md) - 빌드를 외부 CI로 넘기지 않고 VPS 내부 Jenkins가 직접 수행한다. ADR 0021로 폐기되었다.
* [프로젝트별 독립 Compose](0007-per-project-compose.md) - 각 프로젝트가 자기 레포에서 compose와 이미지를 소유한다.
* [nginx 설정의 환경 템플릿화](0008-nginx-env-templates.md) - envsubst 템플릿 한 벌로 로컬과 VPS를 모두 커버한다.
* [Jenkins 설정을 코드로 관리](0009-jenkins-config-as-code.md) - JCasC와 job-dsl로 시스템 설정과 Job을 레포에서 관리한다. ADR 0021로 폐기되었다.
* [SOPS 기반 secret 관리](0010-sops-secrets.md) - secret을 암호화해 레포에 커밋하고 복호화 key만 각 환경에 둔다.
* [인증서 갱신을 컨테이너 안에서 끝낸다](0011-certbot-container-renewal.md) - 상주 certbot이 갱신하고 nginx가 하루 한 번 스스로 reload한다.
* [빌드 결과를 Shared Library로 Mattermost에 알린다](0012-mattermost-build-notification.md) - implicit 라이브러리의 `notifyMattermost()`가 모든 job의 성공·실패를 한 채널에 보낸다. Jenkins 제거 후 각 레포가 발행을 맡는다. vps-infra 알림은 ADR 0023으로 대체한다.
* [DB 스키마 ERD를 Liam으로 빌드해 nginx에서 정적으로 서빙한다](0013-liam-erd-static-hosting.md) - 프로젝트 Jenkins job이 ERD를 빌드해 erd-site 볼륨에 넣고 nginx가 Basic Auth 뒤에서 서빙한다.
* [vps-info는 multibranch job으로 PR을 검증하고 main에서만 배포한다](0014-multibranch-pr-ci.md) - PR마다 Test를 돌려 필수 check로 보고하고, 배포 stage는 main 빌드에서만 실행한다. ADR 0018·0019로 대체되었다.
* [vps-info multibranch가 15분마다 스캔해 유실된 webhook을 보완한다](0015-multibranch-periodic-scan.md) - webhook은 자동 재시도가 없어, 놓친 PR을 주기 스캔으로 잡는다. ADR 0019로 job과 함께 폐기되었다.
* [관측 스택을 VPS에 셀프호스팅하고 Alloy 하나로 수집한다](0016-self-hosted-observability.md) - Grafana·Prometheus·Loki·Tempo를 별도 Compose project로 띄우고 Alloy 하나가 수집한다. Grafana Cloud 방안을 대체한다.
* [외부 요청의 trace는 nginx가 시작한다](0017-nginx-starts-traces.md) - nginx otel 모듈이 trace를 시작해 traceparent로 전파하고, 앱은 이어받기만 한다.
* [vps-info PR 검증을 GitHub Actions로 옮기고 Jenkins는 main 배포만 한다](0018-vps-info-pr-ci-on-github-actions.md) - PR 실패 로그를 GitHub 안에서 보고, Jenkins multibranch는 main만 발견한다. main 배포는 ADR 0019가 대체한다.
* [vps-info 배포를 GitHub Actions + GHCR + SSH forced command로 옮기고 Jenkins job을 없앤다](0019-vps-info-cd-on-github-actions.md) - Actions가 이미지를 GHCR에 올리고, forced command로 묶인 key로 VPS의 deploy.sh에 SHA만 넘긴다.
* [vps-infra 배포를 GitHub Actions + SSH forced command로 옮긴다](0020-infra-cd-on-github-actions.md) - validate 뒤 forced command로 VPS의 ci-deploy.sh에 SHA와 대상만 넘긴다. Jenkinsfile의 순서를 그 스크립트가 실행한다.
* [Jenkins를 VPS에서 걷어낸다](0021-remove-jenkins.md) - 배포가 모두 Actions로 옮겨 Jenkins가 할 일이 없다. `jenkins/`, nginx 라우팅, 관측 스택의 Jenkins 수집을 지우고 컨테이너를 멈춘다.
* [보호 서브도메인을 Basic Auth 대신 Tinyauth SSO로 지킨다](0022-tinyauth-sso.md) - erd·notes·info·grafana를 nginx auth_request + Tinyauth 24시간 쿠키 세션으로 묶고, Grafana는 Auth Proxy로 바꾼다.
* [vps-infra 알림을 자체 호스팅한 ntfy로 옮긴다](0023-ntfy.md) - Actions와 Grafana가 토픽별로 발행하고 Mac이 스트림 하나를 구독한다.
* [GitHub Actions에서 Tailscale을 통해 VPS에 배포한다](0024-tailscale-deploy.md) - 배포 job이 OIDC로 임시 기기를 등록하고 기존 OpenSSH 강제 명령으로 배포한다.
* [장애 조사용 Grafana MCP를 VPS에서 직접 운영한다](0025-self-hosted-grafana-mcp.md) - 운영 배포 전에 ADR 0026으로 대체했다.
* [로컬 vps-obs CLI와 Skill로 장애를 조사한다](0026-vps-obs-cli.md) - 사설 nginx 경로에서 Grafana Viewer로 조회한다.
* [Feed 알림 발행 권한을 CI와 분리한다](0027-collector-notifications.md) - 전용 발행 계정과 발송 장애의 관측 경계를 정한다.
