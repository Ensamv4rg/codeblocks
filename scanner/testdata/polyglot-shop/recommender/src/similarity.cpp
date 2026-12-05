#include <vector>
#include <algorithm>
#include "similarity.h"

std::vector<Item> loadItems() {
    std::vector<Item> items;
    for (int i = 0; i < 100; ++i) {
        items.push_back(Item{i});
    }
    return items;
}

double similarity(const Item& a, const Item& b) {
    return a.id == b.id ? 1.0 : 0.5;
}

void mergeSort(std::vector<Item>& v, int lo, int hi) {
    if (hi - lo < 2) return;
    int mid = (lo + hi) / 2;
    mergeSort(v, lo, mid);
    mergeSort(v, mid, hi);
    std::inplace_merge(v.begin() + lo, v.begin() + mid, v.begin() + hi);
}

std::vector<Item> Recommender::rank(std::vector<Item>& items) {
    for (auto& a : items) {
        for (auto& b : items) {
            a.score += similarity(a, b);
        }
    }
    mergeSort(items, 0, items.size());
    return items;
}
