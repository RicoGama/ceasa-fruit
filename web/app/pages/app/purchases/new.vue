<script setup lang="ts">
definePageMeta({ layout: 'dashboard', permission: 'purchases.edit' })
useHead({ title: 'Novo pedido de compra · CEASA Fruit' })
</script>

<template>
  <PurchasesOrderForm />
</template>
