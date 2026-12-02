<script setup lang="ts">
definePageMeta({ layout: 'portal' })
useHead({ title: 'Área do cliente' })

const portal = usePortalStore()
const firstName = computed(() => portal.me?.account.name.split(' ')[0] ?? '')
const customer = computed(() => portal.me?.customer.tradeName || portal.me?.customer.name)
</script>

<template>
  <div class="space-y-6">
    <div>
      <h1 class="text-2xl font-bold text-highlighted">
        Olá, {{ firstName }}!
      </h1>
      <p class="text-muted">
        Área do cliente de <strong class="text-highlighted">{{ customer }}</strong> na {{ portal.me?.company }}.
      </p>
    </div>

    <div class="grid gap-3 sm:grid-cols-3">
      <NuxtLink to="/portal/produtos" class="rounded-xl border border-default p-4 transition hover:bg-elevated/60" data-testid="portal-card-products">
        <UIcon name="i-lucide-tags" class="size-6 text-primary" />
        <p class="mt-2 font-medium text-highlighted">
          Produtos e preços do dia
        </p>
        <p class="text-sm text-muted">
          Veja os preços de hoje e monte o seu pedido.
        </p>
      </NuxtLink>
      <NuxtLink to="/portal/compras" class="rounded-xl border border-default p-4 transition hover:bg-elevated/60" data-testid="portal-card-purchases">
        <UIcon name="i-lucide-receipt" class="size-6 text-primary" />
        <p class="mt-2 font-medium text-highlighted">
          Minhas compras
        </p>
        <p class="text-sm text-muted">
          Pedidos, itens e o que falta pagar.
        </p>
      </NuxtLink>
      <NuxtLink to="/portal/meus-dados" class="rounded-xl border border-default p-4 transition hover:bg-elevated/60" data-testid="portal-card-profile">
        <UIcon name="i-lucide-id-card" class="size-6 text-primary" />
        <p class="mt-2 font-medium text-highlighted">
          Meus dados
        </p>
        <p class="text-sm text-muted">
          Contato e endereço de entrega.
        </p>
      </NuxtLink>
    </div>
  </div>
</template>
