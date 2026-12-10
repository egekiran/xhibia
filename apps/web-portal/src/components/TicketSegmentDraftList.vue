<script setup lang="ts">
import {
  AlertCircle,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Layers,
  Plus,
  Trash2,
  X,
} from 'lucide-vue-next'
import type { EventType } from '@/types/api'
import { formatEventTypeLabel } from '@/utils/eventTypes'
import {
  BADGE_LABEL_PRESETS,
  createEmptySegmentDraft,
  createPresetSegmentDrafts,
  MAX_PERKS_PER_SEGMENT,
  normalizeNumericInput,
  type TicketSegmentDraft,
} from '@/utils/ticketSegments'

const props = withDefaults(
  defineProps<{
    modelValue: TicketSegmentDraft[]
    eventType: EventType
    disabled?: boolean
  }>(),
  {
    disabled: false,
  },
)

const emit = defineEmits<{
  'update:modelValue': [value: TicketSegmentDraft[]]
}>()

function addSegment(): void {
  emit('update:modelValue', [...props.modelValue, createEmptySegmentDraft()])
}

function removeSegment(id: string): void {
  emit(
    'update:modelValue',
    props.modelValue.filter((row) => row.id !== id),
  )
}

function loadPresetTiers(): void {
  const alreadyCreated = props.modelValue.filter((row) => row.status === 'created')
  const presets = createPresetSegmentDrafts(props.eventType)
  emit('update:modelValue', [...alreadyCreated, ...presets])
}

function addPerk(draft: TicketSegmentDraft): void {
  const value = draft.perkDraft.trim()
  if (!value || draft.perks.length >= MAX_PERKS_PER_SEGMENT) return
  if (!draft.perks.includes(value)) {
    draft.perks.push(value)
  }
  draft.perkDraft = ''
}

function removePerk(draft: TicketSegmentDraft, index: number): void {
  draft.perks.splice(index, 1)
}

function countAdvancedFields(draft: TicketSegmentDraft): number {
  let count = 0
  if (normalizeNumericInput(draft.max_per_user)) count++
  if (draft.sales_starts_at) count++
  if (draft.sales_ends_at) count++
  if (draft.perks.length > 0) count++
  return count
}
</script>

<template>
  <div class="space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div>
        <p class="text-sm font-medium text-slate-900">
          Ticket Segments ({{ modelValue.length }})
        </p>
        <p class="text-xs text-slate-500">
          Configure initial ticket tiers now, or leave empty to add tiers later.
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          :disabled="disabled"
          class="inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
          @click="loadPresetTiers"
        >
          <Layers class="h-3.5 w-3.5" />
          <span>Load {{ formatEventTypeLabel(eventType) }} Presets</span>
        </button>
        <button
          type="button"
          :disabled="disabled"
          class="inline-flex items-center gap-1 rounded-md bg-slate-900 px-2.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="addSegment"
        >
          <Plus class="h-3.5 w-3.5" />
          <span>Add Segment</span>
        </button>
      </div>
    </div>

    <div
      v-if="modelValue.length === 0"
      class="rounded-md border border-dashed border-slate-300 bg-slate-50/70 px-4 py-8 text-center"
    >
      <p class="text-sm font-medium text-slate-700">No ticket segments added yet</p>
      <p class="mt-1 text-xs text-slate-500">
        Load starter presets for a {{ formatEventTypeLabel(eventType).toLowerCase() }} event or add a custom tier.
      </p>
      <div class="mt-3 flex flex-wrap justify-center gap-2">
        <button
          type="button"
          :disabled="disabled"
          class="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-50"
          @click="loadPresetTiers"
        >
          <Layers class="h-3.5 w-3.5" />
          <span>Load Preset Tiers</span>
        </button>
        <button
          type="button"
          :disabled="disabled"
          class="inline-flex items-center gap-1 rounded-md border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-50"
          @click="addSegment"
        >
          <Plus class="h-3.5 w-3.5" />
          <span>Add Custom Tier</span>
        </button>
      </div>
    </div>

    <div v-else class="space-y-3">
      <div
        v-for="(draft, idx) in modelValue"
        :key="draft.id"
        :class="[
          'rounded-lg border p-4 transition-colors',
          draft.status === 'created'
            ? 'border-emerald-200 bg-emerald-50/50'
            : draft.status === 'failed'
              ? 'border-rose-300 bg-rose-50/40'
              : 'border-slate-200 bg-white',
        ]"
      >
        <div class="mb-3 flex items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <span class="text-xs font-semibold uppercase tracking-wide text-slate-500">
              Segment {{ idx + 1 }}
            </span>
            <span
              v-if="draft.status === 'created'"
              class="inline-flex items-center gap-1 rounded bg-emerald-100 px-2 py-0.5 text-[11px] font-medium text-emerald-800"
            >
              <CheckCircle2 class="h-3 w-3" />
              Created
            </span>
            <span
              v-else-if="draft.status === 'failed'"
              class="inline-flex items-center gap-1 rounded bg-rose-100 px-2 py-0.5 text-[11px] font-medium text-rose-800"
            >
              <AlertCircle class="h-3 w-3" />
              Failed — Retry Needed
            </span>
          </div>

          <button
            v-if="draft.status !== 'created'"
            type="button"
            :disabled="disabled"
            :aria-label="`Remove segment ${idx + 1}`"
            class="inline-flex items-center gap-1 rounded px-2 py-1 text-xs text-slate-500 hover:bg-rose-50 hover:text-rose-700 disabled:opacity-40"
            @click="removeSegment(draft.id)"
          >
            <Trash2 class="h-3.5 w-3.5" />
            <span>Remove</span>
          </button>
        </div>

        <div
          v-if="draft.status === 'failed' && draft.error"
          role="alert"
          class="mb-3 rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700"
        >
          {{ draft.error }}
        </div>

        <div
          v-if="draft.status === 'created'"
          class="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-700"
        >
          <div class="flex flex-wrap items-center gap-2">
            <span class="font-semibold text-slate-900">{{ draft.name }}</span>
            <span class="rounded bg-slate-900 px-1.5 py-0.5 text-[10px] font-semibold uppercase text-white">
              {{ draft.badge_label || draft.name }}
            </span>
            <span
              v-if="draft.section"
              class="rounded border border-slate-200 bg-white px-1.5 py-0.5 text-[11px] text-slate-700"
            >
              {{ draft.section }}
            </span>
          </div>
          <span class="font-medium text-slate-600">
            {{
              Number.parseFloat(normalizeNumericInput(draft.price_major) || '0') === 0
                ? 'Free'
                : `${draft.price_major} ${draft.currency}`
            }}
            · Quota {{ draft.quota }}
          </span>
        </div>

        <div v-else class="space-y-3">
          <!-- Primary Fields -->
          <div class="grid gap-3 sm:grid-cols-12">
            <div class="sm:col-span-5">
              <label :for="`seg-name-${draft.id}`" class="block text-xs font-medium text-slate-700">
                Tier name
              </label>
              <input
                :id="`seg-name-${draft.id}`"
                v-model="draft.name"
                type="text"
                required
                :disabled="disabled"
                placeholder="Standard Visitor, VIP Pass..."
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
              />
            </div>

            <div class="sm:col-span-3">
              <label :for="`seg-price-${draft.id}`" class="block text-xs font-medium text-slate-700">
                Price (0 = Free)
              </label>
              <input
                :id="`seg-price-${draft.id}`"
                v-model="draft.price_major"
                type="number"
                min="0"
                step="0.01"
                required
                :disabled="disabled"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
              />
            </div>

            <div class="sm:col-span-2">
              <label :for="`seg-curr-${draft.id}`" class="block text-xs font-medium text-slate-700">
                Currency
              </label>
              <select
                :id="`seg-curr-${draft.id}`"
                v-model="draft.currency"
                :disabled="disabled"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
              >
                <option value="TRY">TRY</option>
                <option value="USD">USD</option>
                <option value="EUR">EUR</option>
              </select>
            </div>

            <div class="sm:col-span-2">
              <label :for="`seg-quota-${draft.id}`" class="block text-xs font-medium text-slate-700">
                Quota
              </label>
              <input
                :id="`seg-quota-${draft.id}`"
                v-model.number="draft.quota"
                type="number"
                min="1"
                required
                :disabled="disabled"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
              />
            </div>
          </div>

          <!-- Badge Label & Section -->
          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label :for="`seg-badge-${draft.id}`" class="block text-xs font-medium text-slate-700">
                Badge Label (optional)
              </label>
              <input
                :id="`seg-badge-${draft.id}`"
                v-model="draft.badge_label"
                type="text"
                maxlength="50"
                :disabled="disabled"
                placeholder="Defaults to tier name"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
              />
              <div class="mt-1.5 flex flex-wrap gap-1">
                <button
                  v-for="preset in BADGE_LABEL_PRESETS"
                  :key="preset"
                  type="button"
                  :disabled="disabled"
                  :class="[
                    'rounded border px-1.5 py-0.5 text-[11px] font-medium transition-colors',
                    draft.badge_label === preset
                      ? 'border-slate-900 bg-slate-900 text-white'
                      : 'border-slate-200 bg-slate-50 text-slate-700 hover:border-slate-400',
                  ]"
                  @click="draft.badge_label = preset"
                >
                  {{ preset }}
                </button>
              </div>
            </div>

            <div>
              <label :for="`seg-section-${draft.id}`" class="block text-xs font-medium text-slate-700">
                Section / Zone (optional)
              </label>
              <input
                :id="`seg-section-${draft.id}`"
                v-model="draft.section"
                type="text"
                maxlength="100"
                :disabled="disabled"
                placeholder="Front Stage, Block A, VIP Lounge..."
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
              />
            </div>
          </div>

          <!-- Collapsible Advanced Rules -->
          <div class="border-t border-slate-100 pt-2">
            <button
              type="button"
              :aria-expanded="draft.showAdvanced"
              class="inline-flex items-center gap-1.5 text-xs font-medium text-slate-600 hover:text-slate-900"
              @click="draft.showAdvanced = !draft.showAdvanced"
            >
              <ChevronUp v-if="draft.showAdvanced" class="h-3.5 w-3.5" />
              <ChevronDown v-else class="h-3.5 w-3.5" />
              <span>Advanced rules (limits, sales window, perks)</span>
              <span
                v-if="countAdvancedFields(draft) > 0"
                class="rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-semibold text-slate-700"
              >
                {{ countAdvancedFields(draft) }} set
              </span>
            </button>

            <div v-if="draft.showAdvanced" class="mt-3 space-y-3 rounded-md border border-slate-200 bg-slate-50/70 p-3">
              <div class="grid gap-3 sm:grid-cols-3">
                <div>
                  <label :for="`seg-max-${draft.id}`" class="block text-xs font-medium text-slate-700">
                    Max Per User
                  </label>
                  <input
                    :id="`seg-max-${draft.id}`"
                    v-model="draft.max_per_user"
                    type="number"
                    min="1"
                    step="1"
                    :disabled="disabled"
                    placeholder="Unlimited"
                    class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-xs focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                  />
                </div>
                <div>
                  <label :for="`seg-start-${draft.id}`" class="block text-xs font-medium text-slate-700">
                    Sales Starts At
                  </label>
                  <input
                    :id="`seg-start-${draft.id}`"
                    v-model="draft.sales_starts_at"
                    type="datetime-local"
                    :disabled="disabled"
                    class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2 py-1.5 text-xs focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                  />
                </div>
                <div>
                  <label :for="`seg-end-${draft.id}`" class="block text-xs font-medium text-slate-700">
                    Sales Ends At
                  </label>
                  <input
                    :id="`seg-end-${draft.id}`"
                    v-model="draft.sales_ends_at"
                    type="datetime-local"
                    :disabled="disabled"
                    class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2 py-1.5 text-xs focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                  />
                </div>
              </div>

              <div>
                <div class="flex items-center justify-between">
                  <label :for="`seg-perk-${draft.id}`" class="text-xs font-medium text-slate-700">
                    Perks (optional)
                  </label>
                  <span class="text-[11px] text-slate-500">
                    {{ draft.perks.length }} / {{ MAX_PERKS_PER_SEGMENT }}
                  </span>
                </div>
                <div class="mt-1.5 flex gap-2">
                  <input
                    :id="`seg-perk-${draft.id}`"
                    v-model="draft.perkDraft"
                    type="text"
                    maxlength="120"
                    :disabled="disabled || draft.perks.length >= MAX_PERKS_PER_SEGMENT"
                    placeholder="e.g. Priority Entry, VIP Lounge"
                    class="block flex-1 rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-xs focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                    @keydown.enter.prevent="addPerk(draft)"
                  />
                  <button
                    type="button"
                    :disabled="disabled || !draft.perkDraft.trim() || draft.perks.length >= MAX_PERKS_PER_SEGMENT"
                    class="inline-flex items-center gap-1 rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-100 disabled:opacity-50"
                    @click="addPerk(draft)"
                  >
                    <Plus class="h-3 w-3" />
                    <span>Add</span>
                  </button>
                </div>

                <div v-if="draft.perks.length > 0" class="mt-2 flex flex-wrap gap-1.5">
                  <span
                    v-for="(perk, pIdx) in draft.perks"
                    :key="`${perk}-${pIdx}`"
                    class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-0.5 text-xs text-slate-700"
                  >
                    <span>{{ perk }}</span>
                    <button
                      type="button"
                      :disabled="disabled"
                      :aria-label="`Remove perk ${perk}`"
                      class="text-slate-400 hover:text-rose-600"
                      @click="removePerk(draft, pIdx)"
                    >
                      <X class="h-3 w-3" />
                    </button>
                  </span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
