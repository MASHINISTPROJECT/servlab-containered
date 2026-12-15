<script setup lang="ts">
const props = withDefaults(defineProps<{
  columns: number
  rows?: number
}>(), {
  rows: 5,
})
</script>

<template>
  <tbody class="skeleton-table-body" aria-hidden="true" role="presentation">
    <tr v-for="row in props.rows" :key="row" class="skeleton-row">
      <td v-for="column in props.columns" :key="column">
        <span class="skeleton-bar" :class="{ 'skeleton-bar-long': column === 1, 'skeleton-bar-short': column === props.columns }"></span>
      </td>
    </tr>
  </tbody>
</template>
