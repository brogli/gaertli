<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { System } from '@wailsio/runtime'
import AutoComplete from 'openvue/autocomplete'
import Button from 'openvue/button'
import Checkbox from 'openvue/checkbox'
import Fieldset from 'openvue/fieldset'
import InputNumber from 'openvue/inputnumber'
import InputText from 'openvue/inputtext'
import Select from 'openvue/select'
import SelectButton from 'openvue/selectbutton'
import { useI18n } from '@/i18n'
import { SECONDARY_BUTTON } from '@/lib/layout'
import { branchSuggestions } from '@/lib/refOptions'
import { useBranchesStore } from '@/stores/branches'
import { useSettingsStore } from '@/stores/settings'
import { useCoreCall } from '@/composables/useCoreCall'
import { darkThemes } from '@/theme/themes'
import { AppService, Facade } from '../../bindings/github.com/brogli/gaertli/internal/app'
import {
  PullMode,
  type EditorProfile,
  type Version,
} from '../../bindings/github.com/brogli/gaertli/internal/core'
import { DiffMode, Theme } from '../../bindings/github.com/brogli/gaertli/internal/settings'
import ErrorBanner from './ErrorBanner.vue'
import FormField from './FormField.vue'

const EMPTY_PROFILE: EditorProfile = { name: '', folderCmd: '', fileCmd: '', fileAtLineCmd: '' }

// On a Windows host Zed opens each file in a window of its own: a lone file
// would join Zed's last active window, and a WSL remote window shows a
// Windows path as an empty file.
const zedFile = System.IsWindows() ? 'zed -n {path}' : 'zed {path}'

// EDITOR_PRESETS fill a profile's fields in one click. IntelliJ has no
// fileAtLineCmd: its line-jump flag isn't verified.
const EDITOR_PRESETS: Record<string, EditorProfile> = {
  Zed: {
    name: 'Zed',
    folderCmd: 'zed {path}',
    fileCmd: zedFile,
    fileAtLineCmd: `${zedFile}:{line}`,
  },
  'VS Code': {
    name: 'VS Code',
    folderCmd: 'code {path}',
    fileCmd: 'code {path}',
    fileAtLineCmd: 'code -g {path}:{line}',
  },
  'IntelliJ IDEA': { name: 'IntelliJ IDEA', folderCmd: 'idea {path}', fileCmd: 'idea {path}' },
  'Sublime Text': {
    name: 'Sublime Text',
    folderCmd: 'subl {path}',
    fileCmd: 'subl {path}',
    fileAtLineCmd: 'subl {path}:{line}',
  },
  'Neovim (terminal)': {
    name: 'Neovim',
    folderCmd: 'x-terminal-emulator -e nvim {path}',
    fileCmd: 'x-terminal-emulator -e nvim {path}',
    fileAtLineCmd: 'x-terminal-emulator -e nvim +{line} {path}',
  },
}

// applyPreset replaces profile's fields with preset's own, never merges: a
// field the preset omits (IntelliJ's fileAtLineCmd) clears the form's value.
function applyPreset(profile: EditorProfile, preset: EditorProfile): void {
  Object.assign(profile, { fileAtLineCmd: '' }, preset)
}

const emit = defineEmits<{ close: [] }>()
const store = useSettingsStore()
const refs = useBranchesStore()
const { error, run, runAndClose } = useCoreCall()
const { t } = useI18n()

interface SettingsForm {
  protectedBranches: string[]
  defaultPullMode: PullMode
  diffMode: DiffMode
  autoFetchIntervalMinutes: number
  ignoreWhitespace: boolean
  markdownPreview: boolean
  debugMode: boolean
}

const form = reactive<SettingsForm>({
  protectedBranches: [],
  defaultPullMode: PullMode.PullMerge,
  diffMode: DiffMode.UnifiedDiff,
  autoFetchIntervalMinutes: 0,
  ignoreWhitespace: false,
  markdownPreview: false,
  debugMode: false,
})

interface Choice {
  label: string
  value: string
}

// choices binds a SelectButton to options; one of them is always chosen.
function choices(options: Choice[]) {
  return { options, optionLabel: 'label', optionValue: 'value', allowEmpty: false }
}

const pullModes = computed<Choice[]>(() => [
  { label: t('settings.pullModeMerge'), value: PullMode.PullMerge },
  { label: t('settings.pullModeRebase'), value: PullMode.PullRebase },
])
const diffModes = computed<Choice[]>(() => [
  { label: t('settings.diffModeUnified'), value: DiffMode.UnifiedDiff },
  { label: t('settings.diffModeSideBySide'), value: DiffMode.SideBySideDiff },
])
// The theme switch's value for the stored "" (follow the OS preference):
// OpenVue's form controls drop an empty initial value, so "" itself would
// show no option selected.
const SYSTEM_THEME = 'system'
const theme = ref<Theme | typeof SYSTEM_THEME>(Theme.SystemTheme)

interface ThemeOption {
  label: string
  value: Theme | typeof SYSTEM_THEME
  swatch?: { background: string; accent: string }
}

// themeOptions lists System, Light, Dark, then the dark themes in the order
// darkThemes declares them, each carrying its own swatch colours.
const themeOptions = computed<ThemeOption[]>(() => [
  { label: t('settings.themeSystem'), value: SYSTEM_THEME },
  { label: t('settings.themeLight'), value: Theme.LightTheme },
  { label: t('settings.themeDark'), value: Theme.DarkTheme },
  ...darkThemes.map((darkTheme) => ({
    label: darkTheme.label,
    value: darkTheme.id,
    swatch: { background: darkTheme.surface[900] ?? '', accent: darkTheme.accent },
  })),
])

// editorProfile is edited directly: the one editor for every environment.
const editorProfile = reactive<EditorProfile>({ ...EMPTY_PROFILE })

// worktreeFolders is edited directly, keyed like Settings.WorktreeFolders.
// Every environment on this host has a field; an entry of a distro not
// found now is kept as stored.
const worktreeFolders = reactive<Record<string, string>>({})

const distros = ref<string[]>([])
const version = ref<Version | null>(null)
const versionLabel = computed(() =>
  version.value
    ? `Gärtli ${version.value.app}${version.value.commit ? ` (${version.value.commit})` : ''}`
    : '',
)
const logPath = ref('')
const logError = ref('')

// loaded keeps the form hidden until it holds the stored settings, which
// would otherwise overwrite a choice made earlier.
const loaded = ref(false)

// environments is the local system ('') and each installed WSL distro.
const environments = computed(() => ['', ...distros.value])

function worktreeFolderLabel(name: string): string {
  return name === '' ? t('settings.worktreeFolder') : t('settings.worktreeFolderWsl', { name })
}

// nonEmptyFolders is worktreeFolders trimmed, without empty entries: an
// empty one means the default.
function nonEmptyFolders(): Record<string, string> {
  return Object.fromEntries(
    Object.entries(worktreeFolders)
      .map(([name, folder]) => [name, folder.trim()])
      .filter(([, folder]) => folder),
  )
}

const protectedBranchSuggestions = ref<string[]>([])

function completeProtectedBranches(event: { query: string }): void {
  protectedBranchSuggestions.value = branchSuggestions(
    refs.refs,
    event.query,
    form.protectedBranches,
  )
}

async function loadForm(): Promise<void> {
  await store.load()
  const s = store.settings
  if (s) {
    form.protectedBranches = s.protectedBranches ?? []
    form.defaultPullMode = s.defaultPullMode
    form.diffMode = s.diffMode
    form.autoFetchIntervalMinutes = s.autoFetchIntervalMinutes
    theme.value = s.theme || SYSTEM_THEME
    form.ignoreWhitespace = s.ignoreWhitespace
    form.markdownPreview = s.markdownPreview
    form.debugMode = s.debugMode
    Object.assign(editorProfile, s.editorProfile)
    Object.assign(worktreeFolders, s.worktreeFolders ?? {})
  }
  loaded.value = true
}

onMounted(() =>
  Promise.all([
    loadForm(),
    // A host without WSL lists none: no "add a distro profile" control.
    run(() => store.loadDistros()).then((found) => (distros.value = found ?? [])),
    Facade.Version().then((v) => (version.value = v)),
    AppService.LogPath().then((log) => {
      logPath.value = log.path
      logError.value = log.error
    }),
  ]),
)

async function submit(): Promise<void> {
  if (!store.settings) return
  const updated = {
    ...store.settings,
    ...form,
    theme: theme.value === SYSTEM_THEME ? Theme.SystemTheme : theme.value,
    editorProfile: { ...editorProfile },
    worktreeFolders: nonEmptyFolders(),
    protectedBranches: form.protectedBranches.map((b) => b.trim()).filter(Boolean),
  }
  await runAndClose(
    () => store.save(updated),
    () => emit('close'),
  )
}
</script>

<template>
  <form v-if="loaded" class="settings-panel flex flex-col gap-4" @submit.prevent="submit">
    <ErrorBanner v-if="error" :error="error" />

    <Fieldset :legend="t('settings.openInEditor')">
      <div class="flex flex-col gap-4">
        <FormField
          v-slot="{ id }"
          :label="
            t('settings.nameLabel', { name: editorProfile.name || t('toolbar.editorFallback') })
          "
        >
          <InputText :id="id" v-model="editorProfile.name" fluid />
        </FormField>
        <FormField v-slot="{ id }" :label="t('settings.folderCommand')">
          <InputText :id="id" v-model="editorProfile.folderCmd" fluid data-test="folder-cmd" />
        </FormField>
        <FormField v-slot="{ id }" :label="t('settings.fileCommand')">
          <InputText :id="id" v-model="editorProfile.fileCmd" fluid />
        </FormField>
        <FormField v-slot="{ id }" :label="t('settings.fileAtLineCommand')">
          <InputText :id="id" v-model="editorProfile.fileAtLineCmd" fluid />
        </FormField>
        <div class="flex flex-wrap items-center gap-2">
          {{ t('settings.preset') }}
          <Button
            v-for="(preset, presetName) in EDITOR_PRESETS"
            :key="presetName"
            v-bind="SECONDARY_BUTTON"
            :label="presetName"
            data-test="editor-preset"
            @click="applyPreset(editorProfile, preset)"
          />
        </div>
      </div>
    </Fieldset>

    <FormField v-slot="{ id }" :label="t('settings.protectedBranches')">
      <AutoComplete
        v-model="form.protectedBranches"
        :suggestions="protectedBranchSuggestions"
        multiple
        fluid
        auto-option-focus
        :input-id="id"
        @complete="completeProtectedBranches"
      />
    </FormField>
    <FormField v-slot="{ labelId }" :label="t('settings.defaultPullMode')">
      <SelectButton
        v-model="form.defaultPullMode"
        v-bind="choices(pullModes)"
        :aria-labelledby="labelId"
      />
    </FormField>
    <FormField v-slot="{ labelId }" :label="t('settings.diffMode')">
      <SelectButton
        v-model="form.diffMode"
        v-bind="choices(diffModes)"
        :aria-labelledby="labelId"
      />
    </FormField>
    <FormField v-slot="{ id }" :label="t('settings.autoFetchInterval')">
      <InputNumber v-model="form.autoFetchIntervalMinutes" :input-id="id" :min="0" />
    </FormField>
    <FormField
      v-for="name in environments"
      :key="name"
      v-slot="{ id }"
      :label="worktreeFolderLabel(name)"
    >
      <InputText
        :id="id"
        v-model="worktreeFolders[name]"
        :placeholder="t('settings.worktreeFolderDefault')"
        fluid
      />
    </FormField>
    <label class="flex flex-wrap items-center gap-2">
      <Checkbox v-model="form.ignoreWhitespace" binary data-test="ignore-whitespace" />
      {{ t('settings.ignoreWhitespace') }}
    </label>
    <label class="flex flex-wrap items-center gap-2">
      <Checkbox v-model="form.markdownPreview" binary data-test="markdown-preview" />
      {{ t('settings.markdownPreview') }}
    </label>
    <label class="flex flex-wrap items-center gap-2">
      <Checkbox v-model="form.debugMode" binary data-test="debug-mode" />
      {{ t('settings.debugMode') }}
    </label>
    <FormField v-slot="{ labelId }" :label="t('settings.theme')">
      <Select
        v-model="theme"
        :options="themeOptions"
        option-label="label"
        option-value="value"
        :aria-labelledby="labelId"
        data-test="theme-select"
        fluid
      >
        <template #option="{ option }">
          <span class="flex items-center gap-2">
            <span
              v-if="option.swatch"
              class="inline-block size-3 shrink-0 rounded-full"
              data-test="theme-swatch"
              :style="{
                background: `linear-gradient(135deg, ${option.swatch.background} 50%, ${option.swatch.accent} 50%)`,
              }"
            />
            {{ option.label }}
          </span>
        </template>
      </Select>
    </FormField>

    <p v-if="logError" data-test="app-log">{{ t('settings.appLogError', { error: logError }) }}</p>
    <p v-else-if="logPath" data-test="app-log" class="font-mono text-sm text-muted-color">
      {{ t('settings.appLog', { path: logPath }) }}
    </p>

    <div class="flex justify-end items-center gap-1.5">
      <p v-if="version" data-test="app-version" class="text-sm text-muted-color">
        {{ versionLabel }}
      </p>
      <Button type="submit" :label="t('settings.save')" />
    </div>
  </form>

  <div v-if="loaded" class="flex flex-col gap-1 text-sm text-muted-color">
    <p class="text-color font-semibold">{{ t('settings.themeCredits') }}</p>
    <ul class="flex flex-col gap-1">
      <li v-for="darkTheme in darkThemes" :key="darkTheme.id" data-test="theme-credit">
        <a :href="darkTheme.credit.url" target="_blank" rel="noreferrer" class="underline">{{
          darkTheme.credit.name
        }}</a>
        — {{ darkTheme.credit.copyright }} ({{ darkTheme.credit.licence }})
      </li>
    </ul>
  </div>
</template>
