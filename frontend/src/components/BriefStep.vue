<script setup lang="ts">
import { computed } from 'vue';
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
    <p id="brief-count" class="count" :class="{ 'count--over': isOverLimit }">
      {{ characterCount }} / {{ BRIEF_MAX_CHARACTERS }} karakter
    </p>
    <p v-if="props.submittedBrief !== null" class="muted">
      Değişen brief yeni bir kampanya olarak açılır; önerilen kitle ve içerik yeniden üretilir.
    </p>
    <div class="actions">
      <button type="submit" class="button button--primary" :disabled="props.isBusy">
        Kitle önerisi al
      </button>
      <button
        v-if="props.submittedBrief !== null"
        type="button"
        class="button"
        :disabled="props.isBusy"
        @click="emit('cancel')"
      >
        Vazgeç
      </button>
    </div>
  </form>
  <template v-else>
    <p class="text">{{ props.submittedBrief }}</p>
    <div v-if="props.canEdit" class="actions">
      <button type="button" class="button" :disabled="props.isBusy" @click="emit('edit')">
        Brief'i değiştir
      </button>
    </div>
  </template>
</template>

<style scoped>
.form {
  display: grid;
  gap: 0.75rem;
}

textarea {
  width: 100%;
  padding: 1rem;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius);
  background: var(--surface);
  color: inherit;
  font: inherit;
  line-height: 1.55;
  resize: vertical;
}

.count {
  font-family: var(--font-number);
  font-size: 0.8125rem;
  color: var(--muted);
}

.count--over {
  color: var(--danger);
}
</style>
