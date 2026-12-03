<script setup lang="ts">
import { PencilLine, Sparkles } from '@lucide/vue';
import { computed } from 'vue';
import { Button } from '@/components/ui/button';
import { BRIEF_MAX_CHARACTERS } from '../api/contract';

const brief = defineModel<string>({ required: true });

const props = defineProps<{
  submittedBrief: string | null;
  isEditing: boolean;
  canEdit: boolean;
  isBusy: boolean;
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
      rows="7"
      aria-describedby="brief-count"
      :aria-invalid="isOverLimit"
      :disabled="props.isBusy"
      placeholder="Örnek: İstanbul ve Ankara'da, son 30 günde sepetine ürün ekleyip satın almayanlara ücretsiz kargo duyurusu"
    />
    <p id="brief-count" class="count hint" :class="{ 'count--over': isOverLimit }">
      {{ characterCount }} / {{ BRIEF_MAX_CHARACTERS }} karakter
    </p>
    <p v-if="props.submittedBrief !== null" class="hint">
      Değişen brief yeni bir kampanya olarak açılır; önerilen kitle ve içerik yeniden üretilir.
    </p>
    <div class="actions">
      <Button type="submit" :disabled="props.isBusy">
        <Sparkles aria-hidden="true" />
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
    </div>
  </form>
  <template v-else>
    <p class="text brief">{{ props.submittedBrief }}</p>
    <div v-if="props.canEdit" class="actions">
      <Button type="button" variant="outline" :disabled="props.isBusy" @click="emit('edit')">
        <PencilLine aria-hidden="true" />
        Brief'i değiştir
      </Button>
    </div>
  </template>
</template>

<style scoped>
.form {
  display: grid;
  gap: 12px;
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
