#!/usr/bin/env python3
"""
Tucker decomposition bridge for haiphen plan extract.

Reads a 3-mode tensor (Service × Action × Object) from stdin as JSON,
performs Tucker decomposition via mode-n SVD, writes decomposition to stdout.

Usage:
    echo '{"data":[...], "dim_s":7, "dim_a":12, "dim_o":15, ...}' | python3 tucker_bridge.py
"""

import json
import sys

import numpy as np
from numpy.linalg import svd


def unfold(T, mode):
    """Mode-n unfolding of a 3-mode tensor.

    Mode 0: rows = dim_s, cols = dim_a * dim_o
    Mode 1: rows = dim_a, cols = dim_s * dim_o
    Mode 2: rows = dim_o, cols = dim_s * dim_a
    """
    return np.moveaxis(T, mode, 0).reshape(T.shape[mode], -1)


def auto_rank(T, threshold=0.05):
    """Select ranks by keeping singular values explaining > threshold of variance per mode."""
    ranks = []
    for mode in range(3):
        U = unfold(T, mode)
        _, s, _ = svd(U, full_matrices=False)
        total = np.sum(s ** 2)
        if total == 0:
            ranks.append(max(1, min(U.shape)))
            continue
        cumvar = np.cumsum(s ** 2) / total
        rank = int(np.searchsorted(cumvar, 1.0 - threshold)) + 1
        rank = max(1, min(rank, min(U.shape)))
        ranks.append(rank)
    return ranks


def tucker_decompose(T, ranks):
    """Higher-Order SVD (HOSVD) Tucker decomposition.

    Returns core tensor G and factor matrices U_s, U_a, U_o.
    """
    factors = []
    for mode in range(3):
        U_full = unfold(T, mode)
        U, _, _ = svd(U_full, full_matrices=False)
        # Truncate to rank
        r = min(ranks[mode], U.shape[1])
        factors.append(U[:, :r])
        ranks[mode] = r  # update if truncated

    # Core tensor: G = T ×₁ U_s^T ×₂ U_a^T ×₃ U_o^T
    G = T.copy()
    for mode in range(3):
        # n-mode product with transpose
        G = np.tensordot(factors[mode].T, G, axes=([1], [mode]))
        # tensordot puts the result mode first; move it back
        G = np.moveaxis(G, 0, mode)

    return G, factors[0], factors[1], factors[2], ranks


def label_coordinates(Ua, action_names):
    """Label each latent coordinate by its dominant action."""
    labels = []
    for col in range(Ua.shape[1]):
        loadings = np.abs(Ua[:, col])
        top_idx = np.argsort(loadings)[::-1][:3]
        top_names = [action_names[i] for i in top_idx if loadings[i] > 0.1]
        if top_names:
            labels.append("+".join(top_names))
        else:
            labels.append(f"latent_{col}")
    return labels


def compute_spectra(T):
    """Compute singular value spectra for each mode."""
    sv = {}
    for i, key in enumerate(["s", "a", "o"]):
        _, s, _ = svd(unfold(T, i), full_matrices=False)
        sv[key] = s.tolist()
    return sv


def main():
    tensor_json = json.load(sys.stdin)

    data = np.array(tensor_json["data"], dtype=np.float64)
    dim_s = tensor_json["dim_s"]
    dim_a = tensor_json["dim_a"]
    dim_o = tensor_json["dim_o"]

    T = data.reshape(dim_s, dim_a, dim_o)

    mode = tensor_json.get("mode", "decompose")
    rank_override = tensor_json.get("ranks")

    # Always compute SVD spectra
    sv = compute_spectra(T)

    if mode == "analyze":
        json.dump({"singular_values": sv}, sys.stdout)
        return

    if rank_override:
        ranks = list(rank_override)
    else:
        ranks = auto_rank(T, threshold=0.05)

    G, Us, Ua, Uo, ranks = tucker_decompose(T, ranks)

    # Explained variance: ||G||_F^2 / ||T||_F^2
    t_norm = np.sum(T ** 2)
    g_norm = np.sum(G ** 2)
    explained = g_norm / t_norm if t_norm > 0 else 0.0

    actions = tensor_json.get("actions", [f"a{i}" for i in range(dim_a)])
    coord_labels = label_coordinates(Ua, actions)

    result = {
        "rank_s": ranks[0],
        "rank_a": ranks[1],
        "rank_o": ranks[2],
        "U_s": Us.tolist(),
        "U_a": Ua.tolist(),
        "U_o": Uo.tolist(),
        "G": G.tolist(),
        "explained_variance": round(float(explained), 6),
        "coordinate_labels": coord_labels,
        "singular_values": sv,
    }

    json.dump(result, sys.stdout)


if __name__ == "__main__":
    main()
