<script setup lang="ts">
import type { RuntimeField } from "@/api";

const props = withDefaults(defineProps<{
  field: RuntimeField;
  value: RuntimeField["value"];
  error?: string | null;
  /** Span the full row in a multi-column grid (used for textareas). */
  wide?: boolean;
}>(), { wide: false });

const emit = defineEmits<{
  change: [value: RuntimeField["value"]];
}>();

function onInput(event: Event) {
  const target = event.target as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;
  if (props.field.type === "int") {
    emit("change", Number(target.value));
  } else if (props.field.type === "float") {
    emit("change", Number(target.value));
  } else {
    emit("change", target.value);
  }
}

function onBoolChange(event: Event) {
  const target = event.target as HTMLInputElement;
  emit("change", target.checked);
}

function fieldValueAsString(): string {
  if (props.value == null) return "";
  return String(props.value);
}
</script>

<template>
  <label :class="['form-control w-full', wide ? 'md:col-span-2' : '']">
    <div class="label pb-1.5">
      <span class="label-text font-medium flex items-center gap-2">
        {{ field.label }}
        <span v-if="field.overridden_by_env" class="badge badge-warning badge-xs">环境变量接管</span>
      </span>
    </div>

    <!-- Select -->
    <select
      v-if="field.type === 'select'"
      :value="fieldValueAsString()"
      class="select select-bordered w-full"
      @change="onInput"
    >
      <option v-for="choice in field.choices ?? []" :key="choice" :value="choice">{{ choice }}</option>
    </select>

    <!-- Boolean toggle -->
    <label v-else-if="field.type === 'bool'" class="flex cursor-pointer items-center gap-3">
      <input
        type="checkbox"
        class="toggle toggle-primary"
        :checked="Boolean(value)"
        @change="onBoolChange"
      />
      <span class="text-sm">{{ value ? "开启" : "关闭" }}</span>
    </label>

    <!-- Integer -->
    <input
      v-else-if="field.type === 'int'"
      :value="value"
      type="number"
      step="1"
      class="input input-bordered w-full"
      :min="field.minimum ?? undefined"
      :max="field.maximum ?? undefined"
      @change="onInput"
    />

    <!-- Float -->
    <input
      v-else-if="field.type === 'float'"
      :value="value"
      type="number"
      step="0.1"
      class="input input-bordered w-full"
      :min="field.minimum ?? undefined"
      :max="field.maximum ?? undefined"
      @change="onInput"
    />

    <!-- Password -->
    <input
      v-else-if="field.type === 'password'"
      :value="fieldValueAsString()"
      type="password"
      autocomplete="off"
      class="input input-bordered w-full font-mono text-sm"
      spellcheck="false"
      @change="onInput"
    />

    <!-- Textarea (multi-line, e.g. JSON request template) -->
    <textarea
      v-else-if="field.type === 'textarea'"
      :value="fieldValueAsString()"
      :rows="field.key.includes('extra_headers') ? 4 : 8"
      class="textarea textarea-bordered w-full font-mono text-xs leading-relaxed"
      spellcheck="false"
      @change="onInput"
    />

    <!-- Text -->
    <input
      v-else
      :value="fieldValueAsString()"
      type="text"
      class="input input-bordered w-full font-mono text-sm"
      spellcheck="false"
      @change="onInput"
    />

    <div class="label pt-1">
      <span v-if="error" class="label-text-alt text-error">{{ error }}</span>
      <span v-else-if="field.overridden_by_env" class="label-text-alt text-warning">重启后仍以对应的 AUDIOBOOK_* 环境变量为准</span>
      <span v-else-if="field.hint" class="label-text-alt text-base-content/50">{{ field.hint }}</span>
      <span v-else-if="field.minimum != null || field.maximum != null" class="label-text-alt text-base-content/50">
        范围 {{ field.minimum ?? "−∞" }} – {{ field.maximum ?? "∞" }}
      </span>
    </div>
  </label>
</template>
