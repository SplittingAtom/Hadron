{{- define "hadron.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "hadron.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- define "hadron.selectorLabels" -}}
app.kubernetes.io/name: {{ include "hadron.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "hadron.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
{{ include "hadron.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/* The image reference: by digest when one is given, otherwise by tag. One is required. */}}
{{- define "hadron.image" -}}
{{- if .Values.image.digest }}
{{- printf "%s@%s" .Values.image.repository .Values.image.digest }}
{{- else if .Values.image.tag }}
{{- printf "%s:%s" .Values.image.repository .Values.image.tag }}
{{- else }}
{{- fail "image.digest is required (or image.tag): CI publishes one image per commit on main and prints its digest in the job summary" }}
{{- end }}
{{- end }}

{{- define "hadron.cnpgClusterName" -}}
{{- printf "%s-pg" (include "hadron.fullname" .) }}
{{- end }}

{{/* The DATABASE_URL env entry alone, read from a Secret in both modes. */}}
{{- define "hadron.databaseURLEnv" -}}
- name: DATABASE_URL
  valueFrom:
    secretKeyRef:
      {{- if eq .Values.postgres.mode "cnpg" }}
      # Created by CloudNativePG for the database's owner.
      name: {{ include "hadron.cnpgClusterName" . }}-app
      key: uri
      {{- else }}
      name: {{ required "postgres.external.existingSecret is required when postgres.mode is external" .Values.postgres.external.existingSecret }}
      key: {{ .Values.postgres.external.urlKey }}
      {{- end }}
{{- end }}

{{/* DATABASE_URL and the wait for a database that is still coming up. */}}
{{- define "hadron.databaseEnv" -}}
{{ include "hadron.databaseURLEnv" . }}
# Wait for a database that is not reachable yet, instead of exiting.
- name: DB_CONNECT_TIMEOUT
  value: "{{ int .Values.config.databaseWaitSeconds }}s"
{{- end }}

{{/* Pod and container security shared by the API pods and the migrate Job. */}}
{{- define "hadron.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: 65532
runAsGroup: 65532
fsGroup: 65532
seccompProfile:
  type: RuntimeDefault
{{- end }}

{{- define "hadron.containerSecurityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities:
  drop: ["ALL"]
{{- end }}

{{/* Comma-separated origins the web UI may write from. */}}
{{- define "hadron.corsOrigins" -}}
{{- $origins := list }}
{{- if .Values.ingress.enabled }}
{{- $origins = append $origins (printf "https://%s" .Values.ingress.host) }}
{{- end }}
{{- range .Values.config.extraCorsOrigins }}
{{- $origins = append $origins . }}
{{- end }}
{{- join "," $origins }}
{{- end }}

{{/*
An object store's configuration from an objectStore values map: the body of a Cluster's
barmanObjectStore, and of a Barman Cloud plugin ObjectStore's spec.configuration, which have
the same shape. Args: store, and serverName for the in-tree method only: the plugin's
ObjectStore refuses the field and takes the folder as a plugin parameter on the Cluster.
*/}}
{{- define "hadron.barmanObjectStore" -}}
destinationPath: {{ .store.destinationPath | quote }}
{{- with .store.endpointURL }}
endpointURL: {{ . | quote }}
{{- end }}
{{- with .serverName }}
serverName: {{ . | quote }}
{{- end }}
s3Credentials:
  accessKeyId:
    name: {{ .store.existingSecret }}
    key: {{ .store.accessKeyIdKey }}
  secretAccessKey:
    name: {{ .store.existingSecret }}
    key: {{ .store.secretAccessKeyKey }}
{{- with .store.endpointCA }}
{{- if .secretName }}
endpointCA:
  name: {{ .secretName }}
  key: {{ .key }}
{{- end }}
{{- end }}
wal:
  compression: gzip
{{- end }}

{{/* The name CloudNativePG knows the Barman Cloud plugin by. */}}
{{- define "hadron.barmanPluginName" -}}
barman-cloud.cloudnative-pg.io
{{- end }}

{{/* The plugin's ObjectStore resources: where this release backs up to, and restores from. */}}
{{- define "hadron.backupObjectStoreName" -}}
{{- include "hadron.cnpgClusterName" . }}
{{- end }}

{{- define "hadron.recoveryObjectStoreName" -}}
{{- printf "%s-recovery" (include "hadron.cnpgClusterName" .) }}
{{- end }}

{{/* The folder this release's database writes its backups to. */}}
{{- define "hadron.backupServerName" -}}
{{- default (include "hadron.cnpgClusterName" .) .Values.postgres.cnpg.backup.objectStore.serverName }}
{{- end }}

{{/*
How long a stopping pod waits for requests in flight once it has stopped listening. The
server's write timeout is 30 seconds; a request that is still running after this is cut off.
*/}}
{{- define "hadron.shutdownTimeoutSeconds" -}}
10
{{- end -}}

{{/*
Drain, shutdown timeout and five seconds of margin: the kubelet kills the container when
this has passed, so it must be longer than the server takes to stop by itself.
*/}}
{{- define "hadron.terminationGracePeriodSeconds" -}}
{{- add (int .Values.config.shutdownDrainSeconds) (int (include "hadron.shutdownTimeoutSeconds" .)) 5 -}}
{{- end -}}

{{/* The API's sign-in settings. With signIn.mode off only the mode is set. */}}
{{- define "hadron.signInEnv" -}}
- name: HADRON_AUTH_MODE
  value: {{ .Values.signIn.mode | quote }}
{{- if ne .Values.signIn.mode "off" }}
{{- $s := .Values.signIn }}
{{- if not .Values.ingress.host }}{{ fail "ingress.host is required when signIn.mode is not off: Catalyst sends people back to it" }}{{ end }}
- name: HADRON_PUBLIC_URL
  value: {{ printf "https://%s" .Values.ingress.host | quote }}
- name: HADRON_CATALYST_URL
  value: {{ required "signIn.catalystUrl is required when signIn.mode is not off" $s.catalystUrl | quote }}
- name: HADRON_CATALYST_CLIENT_ID
  value: {{ required "signIn.clientId is required when signIn.mode is not off" $s.clientId | quote }}
- name: HADRON_ADMIN_GROUP_ID
  value: {{ required "signIn.adminGroupId is required when signIn.mode is not off" $s.adminGroupId | quote }}
- name: HADRON_USER_GROUP_ID
  value: {{ required "signIn.userGroupId is required when signIn.mode is not off" $s.userGroupId | quote }}
- name: HADRON_SESSION_KEY
  valueFrom:
    secretKeyRef:
      name: {{ required "signIn.sessionKey.existingSecret is required when signIn.mode is not off" $s.sessionKey.existingSecret }}
      key: {{ $s.sessionKey.key }}
{{- if $s.directoryKey.existingSecret }}
- name: HADRON_CATALYST_DIRECTORY_KEY
  valueFrom:
    secretKeyRef:
      name: {{ $s.directoryKey.existingSecret }}
      key: {{ $s.directoryKey.key }}
{{- end }}
- name: HADRON_SESSION_IDLE
  value: {{ $s.sessionIdle | quote }}
- name: HADRON_SESSION_MAX
  value: {{ $s.sessionMax | quote }}
- name: HADRON_CATALYST_GRACE
  value: {{ $s.catalystGrace | quote }}
{{- end }}
{{- end }}
