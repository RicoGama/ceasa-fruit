<script setup lang="ts">
definePageMeta({ layout: 'dashboard', permission: 'sales.edit' })
useHead({ title: 'Nova venda · CEASA Fruit' })
</script>

<template>
  <SalesSaleForm :sale="null" />
</template>
