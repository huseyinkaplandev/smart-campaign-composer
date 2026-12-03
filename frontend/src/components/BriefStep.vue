<script setup lang="ts">
import { computed } from 'vue';
import { Button } from '@/components/ui/button';
import { BRIEF_MAX_CHARACTERS } from '../api/contract';
import AppIcon from './AppIcon.vue';
import StepProgress from './StepProgress.vue';

const brief = defineModel<string>({ required: true });

const props = defineProps<{
  submittedBrief: string | null;
  isEditing: boolean;
  canEdit: boolean;
  isBusy: boolean;
  progressText: string | null;
  errorId: string | null;
}>();

const emit = defineEmits<{ submit: []; edit: []; cancel: [] }>();

const characterCount = computed(() => [...brief.value].length);
const isOverLimit = computed(() => characterCount.value > BRIEF_MAX_CHARACTERS);
</script>

<template>
  <form v-if="props.isEditing" class="form" @submit.prevent="emit('submit')">
    <label for="brief">Kampanyayı, hedef kitleyi ve teklifi kendi cümlelerinizle anlatın</label>
    <textarea
      id="brief"
      v-model="brief"
      name="brief"
      autocomplete="off"
      rows="7"
      :aria-describedby="props.errorId === null ? 'brief-count' : `${props.errorId} brief-count`"
      :aria-invalid="isOverLimit || props.errorId !== null"
      :disabled="props.isBusy"
      placeholder="Örnek: İstanbul ve Ankara'da, son 30 günde sepetine ürün ekleyip satın almayanlara ücretsiz kargo duyurusu"
    />
    <p id="brief-count" class="count hint" :class="{ 'count--over': isOverLimit }">
      {{ characterCount }} / {{ BRIEF_MAX_CHARACTERS }} karakter
      <span aria-live="polite">{{ isOverLimit ? '(sınır aşıldı)' : '' }}</span>
    </p>
    <p v-if="props.submittedBrief !== null" class="hint">
      Değişen brief yeni bir kampanya olarak açılır; önerilen kitle ve içerik yeniden üretilir.
    </p>
    <div class="actions">
      <Button type="submit" :disabled="props.isBusy">
        <AppIcon name="sparkle" />
        Kitle önerisi al
      </Button>
      <Button
        v-if="props.submittedBrief !== null"
        type="button"
        variant="ghost"
        :disabled="props.isBusy"
        @click="emit('cancel')"
      >
        Vazgeç
      </Button>
      <StepProgress v-if="props.progressText !== null" :text="props.progressText" />
    </div>
  </form>
  <template v-else>
    <p class="text brief">{{ props.submittedBrief }}</p>
    <div v-if="props.canEdit" class="actions">
      <Button type="button" variant="outline" :disabled="props.isBusy" @click="emit('edit')">
        <AppIcon name="pencil-simple" />
        Brief'i değiştir
      </Button>
    </div>
  </template>
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

/* The keyboard would cover the submit button. */
html[data-keyboard-open] .form .actions {
  position: sticky;
  bottom: var(--keyboard-inset);
  z-index: 1;
  padding-block: 12px;
  background: var(--card);
}

/* A toast is as wide as the screen here: the button is always under it. */
@media (max-width: 1023px) {
  html[data-keyboard-open] .form .actions {
    position: fixed;
    right: 0;
    left: 0;
    z-index: 30;
    padding-inline: var(--panel-gutter);
    border-top: 1px solid var(--brand-line);
  }
}

label {
  font-weight: 500;
}

textarea {
  width: 100%;
  padding: 12px 16px;
  border: 1px solid var(--panel-field-line);
  border-radius: 12px;
  background: #fff;
  color: inherit;
  font: inherit;
  resize: vertical;
}

textarea::placeholder {
  color: var(--brand-muted);
  opacity: 1;
}

textarea:focus-visible {
  border-color: var(--brand-action);
  outline-offset: 0;
}

textarea[aria-invalid='true'] {
  border-color: var(--panel-danger);
}

textarea:disabled {
  background: var(--panel-sunken);
  color: var(--brand-muted);
}

.count {
  font-variant-numeric: tabular-nums;
}

.count--over {
  color: var(--panel-danger);
  font-weight: 600;
}

.brief {
  max-width: 68ch;
}
</style>
