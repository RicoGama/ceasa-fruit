<script setup lang="ts">
// Meus dados: o cadastro como está no sistema. Para mudar, fale com o comercial.
definePageMeta({ layout: 'area', middleware: 'area' })
useHead({ title: 'Meus dados · Área do cliente · Irmãos Faisão' })

interface Profile {
  account: { name: string, email: string }
  customer: { name: string, tradeName: string | null, document: string | null, email: string | null, phone: string | null, whatsapp: string | null, stores: { id: number, code: string, name: string }[]
    address: { postalCode: string | null, street: string | null, number: string | null, complement: string | null, district: string | null, city: string | null, state: string | null } }
}
const { data } = await useFetch<Profile>('/api/area/profile', { server: false })
const doc = (d: string | null) => !d ? '—' : d.length === 14 ? d.replace(/^(\d{2})(\d{3})(\d{3})(\d{4})(\d{2})$/, '$1.$2.$3/$4-$5') : d.replace(/^(\d{3})(\d{3})(\d{3})(\d{2})$/, '$1.$2.$3-$4')
const address = computed(() => {
  const a = data.value?.customer.address
  if (!a) return '—'
  return [[a.street, a.number].filter(Boolean).join(', '), a.complement, a.district, [a.city, a.state].filter(Boolean).join(' - '), a.postalCode ? `CEP ${a.postalCode.replace(/^(\d{5})(\d{3})$/, '$1-$2')}` : ''].filter(Boolean).join(' · ') || '—'
})
</script>

<template>
  <div class="mx-auto max-w-2xl space-y-5">
    <h1 class="font-display text-3xl font-bold">
      Meus dados
    </h1>
    <section v-if="data" class="rounded-2xl border border-black/5 bg-white p-5">
      <dl class="grid gap-4 sm:grid-cols-2">
        <div>
          <dt class="text-xs text-site-ink/60">
            Razão social
          </dt>
          <dd class="font-medium">
            {{ data.customer.name }}
          </dd>
        </div>
        <div>
          <dt class="text-xs text-site-ink/60">
            CNPJ / CPF
          </dt>
          <dd class="font-medium">
            {{ doc(data.customer.document) }}
          </dd>
        </div>
        <div>
          <dt class="text-xs text-site-ink/60">
            Telefone
          </dt>
          <dd class="font-medium">
            {{ data.customer.phone ?? '—' }}
          </dd>
        </div>
        <div>
          <dt class="text-xs text-site-ink/60">
            E-mail do cadastro
          </dt>
          <dd class="font-medium">
            {{ data.customer.email ?? '—' }}
          </dd>
        </div>
        <div class="sm:col-span-2">
          <dt class="text-xs text-site-ink/60">
            Endereço de entrega
          </dt>
          <dd class="font-medium">
            {{ address }}
          </dd>
        </div>
        <div v-if="data.customer.stores.length" class="sm:col-span-2">
          <dt class="text-xs text-site-ink/60">
            Lojas
          </dt>
          <dd class="font-medium">
            {{ data.customer.stores.map(s => `${s.name} (${s.code})`).join(', ') }}
          </dd>
        </div>
        <div class="sm:col-span-2">
          <dt class="text-xs text-site-ink/60">
            Seu acesso
          </dt>
          <dd class="font-medium">
            {{ data.account.name }} · {{ data.account.email }}
          </dd>
        </div>
      </dl>
    </section>
    <UAlert color="info" variant="subtle" icon="i-lucide-info" title="Precisa mudar algum dado?" description="Fale com o comercial da Irmãos Faisão: o cadastro é atualizado no sistema e aparece aqui em seguida." />
  </div>
</template>
