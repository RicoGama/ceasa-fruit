<script setup lang="ts">
// Uma linha do catálogo: categoria, nome, descrição e os botões da cotação.
// Usada em /produtos e na página da Faisão Select.
import { categoryLabel, type CatalogItem } from '~/types/catalog'

defineProps<{ item: CatalogItem }>()
const quote = useQuote()
</script>

<template>
  <li class="flex flex-col gap-4 py-7 sm:flex-row sm:items-center sm:justify-between" data-testid="site-item">
    <div class="min-w-0">
      <p class="text-[0.65rem] text-site-rust">
        {{ categoryLabel[item.category] }}<template v-if="item.selectStatus === 'available'">
          / <span class="font-bold text-site-green" data-testid="site-select-status">Faisão Select disponível hoje</span>
        </template><template v-else-if="item.selectStatus === 'sold_out'">
          / <span class="text-site-ink/60" data-testid="site-select-status">Faisão Select esgotado no momento · sob consulta</span>
        </template><template v-else-if="item.selectOption">
          / Disponível para consulta Select
        </template>
      </p>
      <h2 class="mt-1 font-display text-xl font-extrabold tracking-tight sm:text-2xl">
        {{ item.name }}
      </h2>
      <p v-if="item.description" class="mt-1 text-sm text-site-ink/65">
        {{ item.description }}
      </p>
    </div>
    <div class="flex shrink-0 flex-wrap items-center gap-3">
      <SiteLink v-if="item.line === 'faisaozinho'" to="/#faisaozinho" class="text-xs font-medium text-site-ink/80 hover:text-site-red">
        Conhecer a linha
      </SiteLink>
      <SiteLink v-else-if="item.line === 'select'" to="/faisao-select" class="text-xs font-medium text-site-ink/80 hover:text-site-red">
        Conhecer a linha
      </SiteLink>
      <SiteLink v-else-if="item.selectOption" class="text-xs font-medium text-site-ink/80">
        Ver ficha
      </SiteLink>
      <button
        type="button"
        class="inline-flex items-center gap-2 border px-4 py-3 text-xs font-medium transition"
        :class="quote.has(item.id) ? 'border-site-green bg-site-green/5 text-site-green' : 'border-black/15 bg-white text-site-ink hover:border-site-green'"
        data-testid="site-add"
        @click="quote.toggle({ id: item.id, name: item.name, select: false })"
      >
        <ClientOnly>
          {{ quote.has(item.id) ? 'Na cotação' : 'Adicionar à cotação' }}
          <UIcon :name="quote.has(item.id) ? 'i-lucide-check' : 'i-lucide-plus'" class="size-3.5" />
          <template #fallback>
            Adicionar à cotação <UIcon name="i-lucide-plus" class="size-3.5" />
          </template>
        </ClientOnly>
      </button>
      <button
        v-if="item.selectOption"
        type="button"
        class="inline-flex items-center gap-2 bg-site-green px-4 py-3 text-xs font-medium text-white transition hover:bg-site-ink"
        data-testid="site-add-select"
        @click="quote.toggle({ id: item.id, name: item.name, select: true })"
      >
        <ClientOnly>
          {{ quote.has(item.id, true) ? 'Select na cotação' : 'Cotar Faisão Select' }}
          <UIcon :name="quote.has(item.id, true) ? 'i-lucide-check' : 'i-lucide-plus'" class="size-3.5" />
          <template #fallback>
            Cotar Faisão Select <UIcon name="i-lucide-plus" class="size-3.5" />
          </template>
        </ClientOnly>
      </button>
    </div>
  </li>
</template>
